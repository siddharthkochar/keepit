export interface Segment {
  text: string;
  mark: boolean;
}

/** Splits text so that the words of the search can be shown marked. */
export function segments(text: string, query: string): Segment[] {
  const words = [...new Set(query.toLowerCase().split(/\s+/))]
    .map((w) => w.replace(/^#/, ''))
    .filter(Boolean)
    .sort((a, b) => b.length - a.length);
  if (!words.length || !text) return text ? [{ text, mark: false }] : [];
  const pattern = new RegExp(`(${words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`, 'gi');
  return text
    .split(pattern)
    .map((part, i) => ({ text: part, mark: i % 2 === 1 }))
    .filter((s) => s.text !== '');
}
