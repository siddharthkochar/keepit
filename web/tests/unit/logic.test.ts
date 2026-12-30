import { describe, expect, it } from 'vitest';
import { bookmarklet, bookmarkletSource } from '../../src/lib/bookmarklet';
import { arrange, columnsFor, estimateHeight, pictureRatio } from '../../src/lib/layout';
import { segments } from '../../src/lib/marks';
import { afterSave, applyOrder, applyTags, evaluate, move, normaliseTag } from '../../src/lib/merge';
import { isUrl, shortUrl, siteOf, webLink } from '../../src/lib/url';
import type { Card } from '../../src/lib/types';

describe('web addresses', () => {
  it('saves only a whole http or https address', () => {
    expect(isUrl('https://example.com/a?b=1')).toBe(true);
    expect(isUrl('  HTTP://example.com  ')).toBe(true);
    for (const no of ['example.com', 'https://', 'see https://example.com', 'https://a.com b', 'ftp://a.com', 'javascript:alert(1)', ''])
      expect(isUrl(no), no).toBe(false);
  });
  it('shows the site and a short address', () => {
    expect(siteOf('https://www.reddit.com/r/x')).toBe('reddit.com');
    expect(shortUrl('https://www.example.com/a/')).toBe('example.com/a');
    expect(webLink('javascript:alert(1)')).toBeNull();
  });
});

describe('typing against changes made elsewhere', () => {
  const server = { title: 'Old', text: 'Body' };
  it('saves an edit when the server still has the value it started from', () => {
    expect(evaluate({ title: { base: 'Old', value: 'New' } }, server)).toMatchObject({ save: { title: 'New' }, conflicts: [] });
  });
  it('asks the user when the same field changed elsewhere', () => {
    const r = evaluate({ title: { base: 'Older', value: 'Mine' }, text: { base: 'Body', value: 'Body 2' } }, server);
    expect(r.conflicts).toEqual(['title']);
    expect(r.save).toEqual({ text: 'Body 2' });
  });
  it('forgets an edit the server already has', () => {
    expect(evaluate({ title: { base: 'x', value: 'Old' } }, server).draft).toEqual({});
  });
  it('keeps what was typed while a save was on its way', () => {
    const draft = { title: { base: 'Old', value: 'New and more' }, text: { base: 'Body', value: 'B' } };
    expect(afterSave(draft, { title: 'New', text: 'B' }, { title: 'New', text: 'B' })).toEqual({ title: { base: 'New', value: 'New and more' } });
  });
  it('does not keep a draft only because the server tidied the value', () => {
    expect(afterSave({ title: { base: 'a', value: 'New ' } }, { title: 'New ' }, { title: 'New', text: '' })).toEqual({});
  });
  it('changes tags and picture order on top of the newest copy', () => {
    expect(applyTags(['a', 'b'], { add: 'c' })).toEqual(['a', 'b', 'c']);
    expect(applyTags(['a', 'b'], { add: 'b' })).toEqual(['a', 'b']);
    expect(applyTags(['a', 'b'], { remove: 'a' })).toEqual(['b']);
    expect(normaliseTag('  #Home  Server ')).toBe('home server');
    expect(applyOrder(['1', '2', '3', '4'], ['3', '9', '1', '2'])).toEqual(['3', '1', '2', '4']);
    expect(move(['a', 'b', 'c'], 0, 2)).toEqual(['b', 'c', 'a']);
  });
});

describe('search words', () => {
  it('marks every word, whatever the letter case', () => {
    expect(segments('Ripgrep searches text', 'rip TEXT').filter((s) => s.mark).map((s) => s.text)).toEqual(['Rip', 'text']);
    expect(segments('a.b (c)', '.b (').filter((s) => s.mark).map((s) => s.text)).toEqual(['.b', '(']);
    expect(segments('abc', '')).toEqual([{ text: 'abc', mark: false }]);
  });
});

describe('the grid', () => {
  const card = (key: string, extra: Partial<Card> = {}): Card =>
    ({ key, id: key, title: key, text: '', media: [], jobs: [], tags: [], ...extra }) as unknown as Card;
  const cols = columnsFor(1200);
  const where = (columns: Card[][]) => Object.fromEntries(columns.flatMap((c, i) => c.map((x) => [x.key, i])));

  it('takes as many columns as there is room for', () => {
    expect(cols.count).toBe(4);
    expect(columnsFor(1040).count).toBe(4); // beside the sidebar on a 1366 px screen
    expect(columnsFor(876).count).toBe(3);
    expect(columnsFor(376).count).toBe(2);
    expect(columnsFor(100).count).toBe(1);
  });
  it('gives a long card no more than its most lines', () => {
    const tall = (title: string, text = '') => estimateHeight(card('a', { title, text, complete: true }), 250);
    expect(tall('x'.repeat(200))).toBe(tall('x'.repeat(2000)));
    expect(tall('t', 'word '.repeat(60))).toBe(tall('t', 'word '.repeat(600)));
    expect(tall('t', 'a\nb\nc')).toBeGreaterThan(tall('t', 'a'));
  });
  it('knows the shape of a picture before it has loaded', () => {
    expect(pictureRatio({ type: 'image', thumb: '/t', width: 400, height: 300 } as any)).toBe(0.75);
    expect(pictureRatio({ type: 'image', thumb: '/t', width: 100, height: 900 } as any)).toBe(2);
    expect(pictureRatio({ type: 'video', thumb: '', width: 0, height: 0 } as any)).toBe(9 / 16);
  });
  it('never moves a card to another column when cards change or more arrive', () => {
    const placed = new Map<string, number>();
    const first = Array.from({ length: 12 }, (_, i) => card(`c${i}`, { text: 'word '.repeat(i * 7) }));
    const before = where(arrange(first, cols, placed));
    const grown = first.map((c) => (c.key === 'c1' ? card('c1', { text: 'x'.repeat(150), media: [{ type: 'image', width: 100, height: 900 } as any] }) : c));
    const after = where(arrange([card('new'), ...grown, card('later')], cols, placed));
    for (const c of first) expect(after[c.key], c.key).toBe(before[c.key]);
    expect(after.new).toBe(0);
  });
  it('keeps the order of the list inside each column', () => {
    const list = Array.from({ length: 30 }, (_, i) => card(String(i).padStart(2, '0')));
    for (const column of arrange(list, cols, new Map())) {
      const keys = column.map((c) => c.key);
      expect(keys).toEqual([...keys].sort());
    }
  });
});

describe('the Save to KeepIt bookmark', () => {
  const link = bookmarklet('https://keep.example.com', 'secret%key');
  it('is one javascript: address that the browser can decode', () => {
    expect(link.startsWith('javascript:')).toBe(true);
    expect(link).not.toContain(' ');
    expect(decodeURIComponent(link.slice(11))).toBe(bookmarkletSource('https://keep.example.com', 'secret%key'));
    expect(() => new Function(decodeURIComponent(link.slice(11)))).not.toThrow();
  });
  it('sends the key only to the KeepIt window', () => {
    const code = bookmarkletSource('https://keep.example.com', 'k');
    expect(code).toContain('e.origin!==o||e.source!==w');
    expect(code).toContain('},o)');
    expect(code).not.toMatch(/#u=[^)]*key/);
  });
});
