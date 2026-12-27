// Uploads in pieces: after a dropped connection the server says how far it got and the upload goes on from there.
import { ApiError } from './api';
import type { Item } from './types';

export interface UploadApi {
  start(itemId: string, name: string, size: number): Promise<{ id: string; chunkSize: number }>;
  offset(id: string): Promise<{ offset: number; item?: Item }>;
  put(id: string, offset: number, piece: Blob, signal?: AbortSignal): Promise<{ offset: number; item?: Item }>;
}

export interface UploadFile {
  name: string;
  size: number;
  slice(start: number, end: number): Blob;
}

export interface UploadOptions {
  api: UploadApi;
  itemId: string;
  file: UploadFile;
  /** Id of an earlier upload of the same file. */
  resumeId?: string | null;
  chunkSize?: number;
  onStart?: (id: string) => void;
  onProgress?: (sent: number) => void;
  signal?: AbortSignal;
  wait?: (ms: number) => Promise<void>;
  retries?: number;
}

const DEFAULT_CHUNK = 8 * 1024 * 1024;
const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** Resolves with the item once the last byte has arrived. */
export async function upload(o: UploadOptions): Promise<Item | undefined> {
  const wait = o.wait ?? sleep;
  const retries = o.retries ?? 5;
  let chunk = o.chunkSize ?? DEFAULT_CHUNK;
  let id = o.resumeId ?? '';
  let offset = 0;
  if (id) {
    try {
      const at = await o.api.offset(id);
      offset = at.offset;
      if (offset >= o.file.size && at.item) return at.item;
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 404) throw e;
      id = '';
    }
  }
  if (!id) {
    const made = await o.api.start(o.itemId, o.file.name, o.file.size);
    id = made.id;
    chunk = made.chunkSize || chunk;
  }
  o.onStart?.(id);
  o.onProgress?.(offset);

  let failures = 0;
  for (;;) {
    if (o.signal?.aborted) throw new DOMException('Cancelled', 'AbortError');
    try {
      const at =
        offset >= o.file.size && o.file.size > 0
          ? await o.api.offset(id)
          : await o.api.put(id, offset, o.file.slice(offset, offset + chunk), o.signal);
      const moved = at.offset > offset;
      offset = at.offset;
      o.onProgress?.(offset);
      if (at.item) return at.item;
      if (offset >= o.file.size && !moved) return undefined;
      if (moved) failures = 0;
      else if (++failures > retries) throw new ApiError(0, 'stuck', 'The upload stopped.');
    } catch (e) {
      if (o.signal?.aborted) throw e;
      const status = e instanceof ApiError ? e.status : 0;
      const right = e instanceof ApiError && status === 409 ? (e.data?.offset ?? e.data?.error?.offset) : undefined;
      if (status >= 400 && status < 500 && right === undefined) throw e;
      if (++failures > retries) throw e;
      if (right !== undefined) {
        offset = right;
        continue;
      }
      await wait(Math.min(8000, 500 * 2 ** (failures - 1)));
      try {
        offset = (await o.api.offset(id)).offset;
      } catch {
        // still not reachable: the next try will tell
      }
    }
  }
}
