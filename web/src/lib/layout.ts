// Cards keep the column they were first put in, so nothing jumps when a card changes or more are loaded.
import type { Card } from './types';

export interface Columns {
  count: number;
  width: number;
  gap: number;
}

/** Same numbers as the approved mock-up: up to four columns of 260 px, two on a narrow screen. */
export function columnsFor(mainWidth: number, narrow: boolean): Columns {
  const gap = narrow ? 10 : 16;
  const [max, min] = narrow ? [2, 150] : [4, 260];
  const count = Math.max(1, Math.min(max, Math.floor((mainWidth + gap) / (min + gap))));
  return { count, gap, width: Math.max(0, (mainWidth - gap * (count - 1)) / count) };
}

export function estimateHeight(card: Card, width: number): number {
  const chars = Math.max(10, (width - 30) / 8);
  let h = 27 + 21 * Math.max(1, Math.ceil((card.title.length || 13) / chars)) + 30;
  const picture = card.media.find((m) => m.type !== 'file');
  if (picture) {
    const ratio = picture.width > 0 && picture.height > 0 ? picture.height / picture.width : picture.type === 'video' ? 9 / 16 : 0.75;
    h += width * Math.min(2, ratio);
  } else {
    const text = card.text.slice(0, 150);
    if (text) h += 6 + 22 * (Math.ceil(text.length / chars) + (text.match(/\n/g)?.length ?? 0));
  }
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
