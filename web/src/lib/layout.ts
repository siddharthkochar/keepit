// Cards keep the column they were first put in, so nothing jumps when a card changes or more are loaded.
import { shortUrl } from './url';
import type { Card, Item, Media } from './types';

export interface Columns {
  count: number;
  width: number;
  gap: number;
}

/** `mainWidth` is the room the cards really have: two columns on a phone, up to four where there is more. */
export function columnsFor(mainWidth: number): Columns {
  const small = mainWidth < 600;
  const gap = small ? 12 : 16;
  const [max, min] = small ? [2, 140] : [4, 232];
  const count = Math.max(1, Math.min(max, Math.floor((mainWidth + gap) / (min + gap))));
  return { count, gap, width: Math.max(0, (mainWidth - gap * (count - 1)) / count) };
}

/** The picture or video a card shows. */
export const cardPicture = (item: Item): Media | undefined => item.media.find((m) => m.type !== 'file');

/** Height for each unit of width. Known before the picture has loaded, so the card does not change size. */
export function pictureRatio(m: Media): number {
  if (!m.thumb) return 9 / 16;
  if (m.width > 0 && m.height > 0) return Math.min(2, m.height / m.width);
  return m.type === 'video' ? 9 / 16 : 3 / 4;
}

export const cardTitle = (item: Item) => item.title || (item.url ? shortUrl(item.url) : 'Untitled note');

/** How many lines a text needs when a line holds about `width / letter` letters and breaks between words. */
function lines(text: string, width: number, letter: number, max: number): number {
  const fit = Math.max(8, Math.floor(width / letter));
  let n = 0;
  for (const line of text.split('\n')) {
    let used = 0;
    n++;
    for (const word of line.split(' ')) {
      if (used && used + 1 + word.length > fit) {
        n++;
        used = 0;
      }
      used += (used ? 1 : 0) + word.length;
      // A word longer than the line is cut.
      for (; used > fit && n < max; used -= fit) n++;
    }
    if (n >= max) return max;
  }
  return n;
}

/** Up to three tags, as many as stay readable on the card's one line; the rest become "+N". */
export function shownTags(tags: string[], width: number): string[] {
  let room = width - 26 - 28; // what is left beside "+N"
  let n = 0;
  while (n < Math.min(3, tags.length) && (room -= Math.max(40, tags[n].length * 7 + 24) + 4) >= -4) n++;
  return tags.slice(0, Math.max(1, n));
}

// The numbers follow the card rules in app.css. On a touch screen the tag row is 8px taller.
const touch = globalThis.matchMedia?.('(pointer: coarse)').matches ?? false;

export function estimateHeight(card: Card, width: number): number {
  const inner = width - 26;
  let h = 26 + 22 * lines(cardTitle(card), inner, 8.6, 3) + 32;
  if (card.tags.length) h += touch ? 40 : 32;
  if (card.ask?.length) h += 60 + 20 * lines(`Share this with ${card.ask[0].people.join(', ')}?`, inner, 7.4, 3);
  const picture = cardPicture(card);
  if (picture) h += (width - 2) * pictureRatio(picture);
  const working = !card.pending?.error && card.jobs.some((j) => j.state === 'waiting' || j.state === 'running');
  if (working) h += 12 + 20 * card.jobs.filter((j) => j.state !== 'none').length;
  else if (card.pending?.error) h += 8 + 20 * lines(`Not saved yet. ${card.pending.error}`, inner - 28, 7.4, 4) + 52;
  else if (card.needsBrowser || card.jobs.some((j) => j.state === 'failed')) h += 28;
  else if (card.match && card.match.field !== 'title') h += 8 + 20 * lines(card.match.line, inner, 7.4, 3);
  else if (!picture && card.text) h += 8 + 20 * lines(card.text, inner, 7.4, 5);
  return Math.round(h);
}

/**
 * Puts each card in a column. `placed` remembers the columns and is updated.
 * New cards in front of all known ones go to the left columns; others go to the shortest column.
 */
export function arrange(cards: Card[], cols: Columns, placed: Map<string, number>): Card[][] {
  const out: Card[][] = Array.from({ length: cols.count }, () => []);
  const heights = new Array<number>(cols.count).fill(0);
  let firstKnown = cards.findIndex((c) => placed.has(c.key));
  if (firstKnown < 0) firstKnown = 0;
  cards.forEach((card, i) => {
    let col = placed.get(card.key);
    if (col === undefined || col >= cols.count) {
      col = i < firstKnown ? (firstKnown - 1 - i) % cols.count : heights.indexOf(Math.min(...heights));
      placed.set(card.key, col);
    }
    out[col].push(card);
    heights[col] += estimateHeight(card, cols.width) + cols.gap;
  });
  return out;
}
