// The last known main list, so the next visit shows it at once. Cleared on sign-out.
import type { Item, TagCount } from './types';

export interface Snapshot {
  userId: string;
  items: Item[];
  tags: TagCount[];
  total: number;
}

const DB = 'keepit';
const STORE = 'kv';

function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB, 1);
    req.onupgradeneeded = () => req.result.createObjectStore(STORE);
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

async function run<T>(mode: IDBTransactionMode, work: (s: IDBObjectStore) => IDBRequest<T>): Promise<T | undefined> {
  try {
    const db = await open();
    return await new Promise((resolve, reject) => {
      const tx = db.transaction(STORE, mode);
      const req = work(tx.objectStore(STORE));
      tx.oncomplete = () => {
        db.close();
        resolve(req.result);
      };
      tx.onerror = tx.onabort = () => {
        db.close();
        reject(tx.error);
      };
    });
  } catch {
    return undefined;
  }
}

let generation = 0;

export async function readSnapshot(userId: string): Promise<Snapshot | null> {
  const s = (await run('readonly', (store) => store.get('home'))) as Snapshot | undefined;
  return s && s.userId === userId ? s : null;
}

let timer: ReturnType<typeof setTimeout> | undefined;
export function writeSnapshot(make: () => Snapshot) {
  clearTimeout(timer);
  const asked = generation;
  timer = setTimeout(() => {
    if (asked === generation) void run('readwrite', (store) => store.put(make(), 'home'));
  }, 500);
}

export async function clearSnapshot() {
  generation++;
  clearTimeout(timer);
  await run('readwrite', (store) => store.clear());
}
