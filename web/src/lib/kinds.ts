import type { IconName } from '../components/Icon.svelte';
import type { KindFilter } from './list.svelte';

export const KINDS: { kind: KindFilter; name: string; short: string; icon: IconName }[] = [
  { kind: 'all', name: 'All items', short: 'All', icon: 'items' },
  { kind: 'video', name: 'Videos', short: 'Videos', icon: 'video' },
  { kind: 'image', name: 'Images', short: 'Images', icon: 'image' },
  { kind: 'article', name: 'Articles', short: 'Articles', icon: 'article' },
  { kind: 'note', name: 'Notes', short: 'Notes', icon: 'note' },
];
