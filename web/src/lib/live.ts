// Live updates from GET /events.
import { BASE } from './api';
import type { Item } from './types';

export type LiveEvent =
  | { type: 'item'; item: Item }
  | { type: 'removed'; id: string }
  | { type: 'tags' }
  /** The private screen was opened or locked, or a tag became private or visible. */
  | { type: 'private' }
  | { type: 'reconnected' };

const listeners = new Set<(e: LiveEvent) => void>();
export function onLive(fn: (e: LiveEvent) => void) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function emit(e: LiveEvent) {
  for (const fn of listeners) fn(e);
}

let source: EventSource | null = null;
let again: ReturnType<typeof setTimeout> | undefined;
let lost = false;

export function connect() {
  disconnect();
  source = new EventSource(BASE + '/events');
  const data = (e: Event) => JSON.parse((e as MessageEvent).data);
  source.addEventListener('item', (e) => emit({ type: 'item', item: data(e) }));
  source.addEventListener('removed', (e) => emit({ type: 'removed', id: data(e).id }));
  source.addEventListener('tags', () => emit({ type: 'tags' }));
  source.addEventListener('private', () => emit({ type: 'private' }));
  source.onopen = () => {
    if (lost) emit({ type: 'reconnected' });
    lost = false;
  };
  source.onerror = () => {
    lost = true;
    // The browser retries by itself unless the answer was an error.
    if (source?.readyState === EventSource.CLOSED) again = setTimeout(connect, 5000);
  };
}

export function disconnect() {
  clearTimeout(again);
  source?.close();
  source = null;
}
