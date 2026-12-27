import { describe, expect, it } from 'vitest';
import { parse, safeHref, type Node } from '../../src/lib/markdown';

function all(nodes: Node[]): Node[] {
  return nodes.flatMap((n) => [n, ...('c' in n ? all(n.c) : [])]);
}
const links = (s: string) => all(parse(s)).flatMap((n) => (n.t === 'a' ? [n.href] : []));
const textOf = (s: string) => all(parse(s)).map((n) => (n.t === 'text' ? n.v : '')).join('');

describe('text written as Markdown', () => {
  it('shows headings, lists, quotes and code', () => {
    const types = all(parse('# Title\n\n- one\n- two\n  - deeper\n\n1. first\n\n> said\n\n```\n<x>\n```\n\n**bold** *soft* `a<b` ~~no~~')).map((n) => n.t);
    for (const t of ['h', 'ul', 'li', 'ol', 'quote', 'pre', 'strong', 'em', 'code', 'del']) expect(types).toContain(t);
  });
  it('keeps single line breaks', () => {
    expect(all(parse('one\ntwo')).map((n) => n.t)).toContain('br');
  });
  it('does not treat a #tag as a heading', () => {
    expect(parse('#home')[0].t).toBe('p');
  });
  it('allows only http, https and mailto links', () => {
    expect(links('[a](https://a.com) [b](mailto:x@y.z) <http://c.com> see https://d.com/x_(1).')).toEqual([
      'https://a.com',
      'mailto:x@y.z',
      'http://c.com',
      'https://d.com/x_(1)',
    ]);
    for (const bad of [
      '[x](javascript:alert(1))',
      '[x](JaVaScRiPt:alert(1))',
      '[x](java\tscript:alert(1))',
      '[x]( javascript:alert(1))',
      '[x](data:text/html;base64,AAAA)',
      '[x](vbscript:x)',
      '[x](//evil.com)',
      '[x](/api/v1/logout)',
      '<javascript:alert(1)>',
      '![x](javascript:alert(1))',
    ])
      expect(links(bad), bad).toEqual([]);
    expect(safeHref('java\u0000script:alert(1)')).toBeNull();
  });
  it('shows HTML as plain characters', () => {
    const src = '<img src=x onerror=alert(1)> <script>alert(2)</script>';
    expect(textOf(src)).toBe(src);
    expect(all(parse(src)).every((n) => ['p', 'text', 'br'].includes(n.t))).toBe(true);
  });
  it('shows a picture from another site as a link, never as a picture', () => {
    const nodes = all(parse('![cat](https://other.example/cat.png)'));
    expect(nodes.map((n) => n.t)).toEqual(['p', 'a', 'text']);
  });
  it('stays fast on long and unfinished text', () => {
    const start = Date.now();
    parse('*a '.repeat(20000));
    parse('['.repeat(20000));
    parse('> '.repeat(2000) + 'x');
    parse('- '.repeat(2000) + 'x');
    expect(Date.now() - start).toBeLessThan(3000);
  });
});
