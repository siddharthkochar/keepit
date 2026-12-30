export const BASE = '/api/v1';

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public data: any = null,
  ) {
    super(message);
  }
}

let onSignedOut: () => void = () => {};
export function whenSignedOut(fn: () => void) {
  onSignedOut = fn;
}

let onLocked: () => void = () => {};
/** Something private was asked for while it is locked. */
export function whenLocked(fn: () => void) {
  onLocked = fn;
}

export interface Options {
  body?: unknown;
  raw?: Blob;
  signal?: AbortSignal;
  base?: string;
}

export async function request<T = any>(method: string, path: string, opts: Options = {}): Promise<T> {
  const headers: Record<string, string> = {};
  let body: BodyInit | undefined;
  if (method !== 'GET') headers['X-KeepIt'] = '1';
  if (opts.raw) {
    headers['Content-Type'] = 'application/octet-stream';
    body = opts.raw;
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(opts.body);
  }
  let res: Response;
  try {
    res = await fetch((opts.base ?? BASE) + path, { method, headers, body, signal: opts.signal, credentials: 'same-origin' });
  } catch (e) {
    if (opts.signal?.aborted) throw e;
    throw new ApiError(0, 'offline', 'Cannot reach KeepIt. Check your connection.');
  }
  const type = res.headers.get('content-type') ?? '';
  const data: any = type.includes('json') ? await res.json().catch(() => null) : null;
  if (!res.ok) {
    if (res.status === 401 && path !== '/login' && path !== '/clip') onSignedOut();
    if (data?.error?.code === 'locked') onLocked();
    const fallback = res.status === 413 ? 'This is too big.' : res.status >= 500 ? 'KeepIt had a problem. Try again.' : 'That did not work.';
    throw new ApiError(res.status, data?.error?.code ?? '', data?.error?.message || fallback, data);
  }
  return data as T;
}

export const get = <T = any>(path: string, signal?: AbortSignal) => request<T>('GET', path, { signal });
export const post = <T = any>(path: string, body?: unknown) => request<T>('POST', path, { body });
export const patch = <T = any>(path: string, body: unknown) => request<T>('PATCH', path, { body });
export const del = <T = any>(path: string) => request<T>('DELETE', path);
