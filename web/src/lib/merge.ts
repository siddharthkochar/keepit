// Unsaved typing against changes made elsewhere. A draft remembers the value the user started from (`base`).

export type Field = 'title' | 'text';
export const FIELDS: Field[] = ['title', 'text'];

export interface Edit {
  base: string;
  value: string;
}

export type Draft = Partial<Record<Field, Edit>>;

export interface Evaluation {
  /** Edits that can be sent to the server. */
  save: Partial<Record<Field, string>>;
  /** Fields changed both here and elsewhere: the user has to choose. */
  conflicts: Field[];
  /** The draft without edits the server already has. */
  draft: Draft;
}

export function evaluate(draft: Draft, server: Record<Field, string>): Evaluation {
  const out: Evaluation = { save: {}, conflicts: [], draft: {} };
  for (const field of FIELDS) {
    const edit = draft[field];
    if (!edit || server[field] === edit.value) continue;
    out.draft[field] = edit;
    if (server[field] === edit.base) out.save[field] = edit.value;
    else out.conflicts.push(field);
  }
  return out;
}

/** After a save: keeps only what was typed after the request was sent. */
export function afterSave(draft: Draft, sent: Partial<Record<Field, string>>, saved: Record<Field, string>): Draft {
  const out: Draft = {};
  for (const field of FIELDS) {
    const edit = draft[field];
    if (!edit) continue;
    if (sent[field] === undefined) out[field] = edit;
    else if (edit.value !== sent[field] && edit.value !== saved[field]) out[field] = { base: saved[field], value: edit.value };
  }
  return out;
}

export function normaliseTag(raw: string): string {
  return raw.trim().replace(/^#+/, '').replace(/\s+/g, ' ').trim().toLowerCase();
}

export interface TagChange {
  add?: string;
  remove?: string;
}

export function applyTags(tags: string[], change: TagChange): string[] {
  let out = tags;
  if (change.remove !== undefined) out = out.filter((t) => t !== change.remove);
  if (change.add !== undefined && !out.includes(change.add)) out = [...out, change.add];
  return out;
}

/** Puts `ids` into the wanted order; ids that are new keep their place at the end, removed ones are dropped. */
export function applyOrder(current: string[], wanted: string[]): string[] {
  const have = new Set(current);
  const listed = new Set(wanted);
  return [...wanted.filter((id) => have.has(id)), ...current.filter((id) => !listed.has(id))];
}

export function move<T>(list: T[], from: number, to: number): T[] {
  const out = list.slice();
  if (from < 0 || from >= out.length) return out;
  const [one] = out.splice(from, 1);
  out.splice(Math.max(0, Math.min(to, out.length)), 0, one);
  return out;
}
