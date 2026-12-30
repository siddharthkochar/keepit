export type Kind = 'video' | 'image' | 'article' | 'note';

export interface Media {
  id: string;
  type: 'image' | 'video' | 'file';
  name: string;
  mime: string;
  size: number;
  width: number;
  height: number;
  duration: number;
  url: string;
  thumb: string;
}

export interface Job {
  part: 'text' | 'images' | 'video' | 'tags';
  state: 'waiting' | 'running' | 'done' | 'failed' | 'none';
  message: string;
  progress: number;
}

export interface Item {
  id: string;
  version: number;
  kind: Kind;
  url: string;
  site: string;
  title: string;
  text: string;
  tags: string[];
  created: string;
  updated: string;
  trashedAt: string | null;
  complete: boolean;
  media: Media[];
  jobs: Job[];
  needsBrowser: boolean;
  /** The item's own mark. `hidden` is also true because of a private tag. */
  private?: boolean;
  hidden?: boolean;
  match?: { field: 'title' | 'tag' | 'file' | 'text'; line: string };
  existing?: boolean;
  /** The people who can see it now. */
  sharedWith?: string[];
  /** Tags that are shared, but were not put there by the owner: the item waits for Yes or No. */
  ask?: Ask[];
}

export interface Ask {
  tag: string;
  people: string[];
}

export interface Person {
  id: string;
  name: string;
}

/** What another person shared, as far as it may be seen. Not an Item: most of an item is left out. */
export interface SharedItem {
  id: string;
  kind: Kind;
  url: string;
  site: string;
  title: string;
  text: string;
  created: string;
  updated: string;
  /** Only the tags that are shared. */
  tags: string[];
  media: Media[];
  owner: Person;
}

export interface SharedPage {
  items: SharedItem[];
  next: string | null;
  total: number;
  /** Everyone who shares something with me. */
  people: Person[];
}

/** What I share. */
export interface Shares {
  tags: { name: string; people: Person[]; shared: number; waiting: number }[];
  items: { item: Item; people: Person[] }[];
}

/** What sharing a tag would show, and what would wait. */
export interface TagShare {
  people: Person[];
  shared: { id: string; title: string }[];
  /** `no`: the owner already answered No. */
  waiting: { id: string; title: string; no?: boolean }[];
}

/** An item as it is shown in a list. `key` stays the same when a card that is being saved gets its real id. */
export interface Card extends Item {
  key: string;
  /** Set while the server has not answered yet. */
  pending?: { url: string; error: string };
}

export interface Page {
  items: Item[];
  next: string | null;
  total: number;
}

export interface TagCount {
  name: string;
  count: number;
}

export interface User {
  id: string;
  name: string;
  admin: boolean;
}

export interface Status {
  setupNeeded: boolean;
  user: User | null;
  version: string;
}

export interface Me {
  user: User;
  storageUsed: number;
  storageLimit: number;
  saveKey: string;
}
