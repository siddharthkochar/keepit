import { describe, expect, it } from 'vitest';
import { ApiError } from '../../src/lib/api';
import { upload, type UploadApi } from '../../src/lib/upload';

const content = new Uint8Array(95).map((_, i) => i);
const file = { name: 'a.bin', size: content.length, slice: (a: number, b: number) => new Blob([content.slice(a, b)]) };
const item = { id: 'i1' } as any;

/** Keeps the bytes; `faults` says what goes wrong on which call to put. */
function server(faults: Record<number, 'drop' | 'half' | 'wrong' | 'refuse'> = {}) {
  let got: number[] = [];
  let puts = 0;
  let starts = 0;
  const api: UploadApi = {
    start: async () => {
      starts++;
      got = [];
      return { id: 'up1', chunkSize: 20 };
    },
    offset: async (id) => {
      if (id !== 'up1') throw new ApiError(404, 'not_found', 'unknown');
      return { offset: got.length, ...(got.length >= file.size ? { item } : {}) };
    },
    put: async (_id, offset, piece) => {
      const fault = faults[++puts];
      if (fault === 'refuse') throw new ApiError(413, 'too_big', 'Too big');
      if (offset !== got.length || fault === 'wrong') throw new ApiError(409, 'wrong_offset', 'wrong', { offset: got.length });
      const bytes = [...new Uint8Array(await piece.arrayBuffer())];
      if (fault === 'half') got.push(...bytes.slice(0, 7));
      if (fault) throw new ApiError(0, 'offline', 'gone');
      got.push(...bytes);
      return { offset: got.length, ...(got.length >= file.size ? { item } : {}) };
    },
  };
  return { api, bytes: () => got, puts: () => puts, starts: () => starts };
}
const run = (s: ReturnType<typeof server>, extra = {}) => upload({ api: s.api, itemId: 'i1', file, wait: async () => {}, ...extra });

describe('uploads in pieces', () => {
  it('sends the whole file and returns the item', async () => {
    const s = server();
    const progress: number[] = [];
    expect(await run(s, { onProgress: (n: number) => progress.push(n) })).toBe(item);
    expect(s.bytes()).toEqual([...content]);
    expect(progress).toEqual([0, 20, 40, 60, 80, 95]);
  });
  it('goes on from where the server got to after lost connections', async () => {
    const s = server({ 2: 'half', 4: 'drop', 5: 'wrong' });
    expect(await run(s)).toBe(item);
    expect(s.bytes()).toEqual([...content]);
  });
  it('resumes an earlier upload of the same file', async () => {
    const s = server({ 3: 'refuse' });
    await expect(run(s)).rejects.toThrow('Too big');
    expect(s.bytes().length).toBe(40);
    expect(await run(s, { resumeId: 'up1', chunkSize: 20 })).toBe(item);
    expect(s.starts()).toBe(1);
    expect(s.bytes()).toEqual([...content]);
  });
  it('starts again when the earlier upload is gone', async () => {
    const s = server();
    expect(await run(s, { resumeId: 'old' })).toBe(item);
    expect(s.starts()).toBe(1);
  });
  it('gives up after several failures', async () => {
    const s = server(Object.fromEntries(Array.from({ length: 20 }, (_, i) => [i + 1, 'drop' as const])));
    await expect(run(s, { retries: 3 })).rejects.toThrow('gone');
    expect(s.puts()).toBe(4);
  });
  it('stops when cancelled', async () => {
    const abort = new AbortController();
    abort.abort();
    const s = server();
    await expect(run(s, { signal: abort.signal })).rejects.toThrow('Cancelled');
    expect(s.puts()).toBe(0);
  });
});
