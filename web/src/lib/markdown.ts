// A small Markdown reader. It returns a tree; the page builds elements from it with textContent only,
// so HTML written inside the text is always shown as plain characters.

export type Node =
  | { t: 'text'; v: string }
  | { t: 'br' }
  | { t: 'hr' }
  | { t: 'code'; v: string }
  | { t: 'pre'; v: string }
  | { t: 'a'; href: string; c: Node[] }
  | { t: 'p' | 'ul' | 'li' | 'quote' | 'em' | 'strong' | 'del'; c: Node[] }
  | { t: 'ol'; start: number; c: Node[] }
  | { t: 'h'; level: number; c: Node[] };

const MAX_DEPTH = 6;

/** Returns the address if it is http, https or mailto, otherwise null. */
export function safeHref(raw: string): string | null {
  const url = raw.replace(/[\u0000-\u0020\u007f-\u009f]/g, '');
  return /^(https?:\/\/|mailto:)./i.test(url) ? url : null;
}

const fence = /^ {0,3}(```|~~~)/;
const heading = /^ {0,3}(#{1,6})[ \t]+(.*)$/;
const rule = /^ {0,3}([-*_])( *\1){2,} *$/;
const quote = /^ {0,3}> ?/;
const listItem = /^( *)([-*+]|\d{1,9}[.)])[ \t]+(.*)$/;

export function parse(source: string, depth = 0): Node[] {
  const lines = source.replace(/\r\n?/g, '\n').split('\n');
  const out: Node[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }
    const f = line.match(fence);
    if (f) {
      const body: string[] = [];
      for (i++; i < lines.length && !lines[i].trim().startsWith(f[1]); i++) body.push(lines[i]);
      i++;
      out.push({ t: 'pre', v: body.join('\n') });
      continue;
    }
    const h = line.match(heading);
    if (h) {
      out.push({ t: 'h', level: h[1].length, c: inline(h[2].trim()) });
      i++;
      continue;
    }
    if (rule.test(line)) {
      out.push({ t: 'hr' });
      i++;
      continue;
    }
    if (quote.test(line) && depth < MAX_DEPTH) {
      const body: string[] = [];
      for (; i < lines.length && quote.test(lines[i]); i++) body.push(lines[i].replace(quote, ''));
      out.push({ t: 'quote', c: parse(body.join('\n'), depth + 1) });
      continue;
    }
    if (listItem.test(line) && depth < MAX_DEPTH) {
      i = list(lines, i, out, depth);
      continue;
    }
    const para: Node[] = [];
    do {
      if (para.length) para.push({ t: 'br' });
      para.push(...inline(lines[i].replace(/\\$/, '').trim()));
      i++;
    } while (i < lines.length && lines[i].trim() && !startsBlock(lines[i], depth));
    out.push({ t: 'p', c: para });
  }
  return out;
}

function startsBlock(line: string, depth: number): boolean {
  if (fence.test(line) || heading.test(line) || rule.test(line)) return true;
  return depth < MAX_DEPTH && (quote.test(line) || listItem.test(line));
}

function list(lines: string[], i: number, out: Node[], depth: number): number {
  const first = lines[i].match(listItem)!;
  const indent = first[1].length;
  const ordered = /\d/.test(first[2]);
  const items: Node[] = [];
  while (i < lines.length) {
    const m = lines[i].match(listItem);
    if (!m || m[1].length !== indent || /\d/.test(m[2]) !== ordered || rule.test(lines[i])) break;
    const rest: string[] = [];
    for (i++; i < lines.length; i++) {
      const line = lines[i];
      const spaces = line.length - line.trimStart().length;
      if (!line.trim()) {
        const next = lines[i + 1];
        if (next !== undefined && next.length - next.trimStart().length > indent && next.trim()) continue;
        break;
      }
      if (spaces <= indent) break;
      rest.push(line.slice(Math.min(spaces, indent + 2)));
    }
    const children = inline(m[3]);
    if (rest.length) children.push(...parse(rest.join('\n'), depth + 1));
    items.push({ t: 'li', c: children });
    // A blank line between two items of the same list does not end it.
    if (i < lines.length && !lines[i].trim()) {
      const next = lines[i + 1]?.match(listItem);
      if (next && next[1].length === indent && /\d/.test(next[2]) === ordered) i++;
    }
  }
  out.push(ordered ? { t: 'ol', start: parseInt(first[2], 10), c: items } : { t: 'ul', c: items });
  return i;
}

const bare = /^https?:\/\/[^\s<>]+/i;

function inline(s: string, depth = 0): Node[] {
  const out: Node[] = [];
  const missing = new Set<string>(); // closers already known to be absent, so long texts stay fast
  let text = '';
  const push = (node: Node) => {
    if (text) out.push({ t: 'text', v: text });
    text = '';
    out.push(node);
  };
  const find = (closer: string, from: number) => {
    if (missing.has(closer)) return -1;
    const at = s.indexOf(closer, from);
    if (at < 0) missing.add(closer);
    return at;
  };
  let i = 0;
  while (i < s.length) {
    const ch = s[i];
    if (ch === '\\' && i + 1 < s.length && /[!-/:-@[-`{-~]/.test(s[i + 1])) {
      text += s[i + 1];
      i += 2;
      continue;
    }
    if (ch === '`') {
      const end = find('`', i + 1);
      if (end > i + 1) {
        push({ t: 'code', v: s.slice(i + 1, end) });
        i = end + 1;
        continue;
      }
    }
    if (ch === '[' || (ch === '!' && s[i + 1] === '[')) {
      const open = ch === '!' ? i + 1 : i;
      const mid = find('](', open + 1);
      const end = mid < 0 ? -1 : closingParen(s, mid + 2);
      // A "[" between the two means this one is not the start of the link.
      if (end > 0 && !s.slice(open + 1, mid).includes('[') && depth < MAX_DEPTH) {
        const target = s.slice(mid + 2, end).trim().split(/\s+["']/)[0].replace(/^<|>$/g, '');
        const href = safeHref(target);
        const label = s.slice(open + 1, mid);
        if (href) {
          // Pictures from other sites are never loaded: they are shown as links.
          push({ t: 'a', href, c: label ? inline(label, depth + 1) : [{ t: 'text', v: href }] });
        } else {
          text += label;
        }
        i = end + 1;
        continue;
      }
    }
    if (ch === '<') {
      const end = find('>', i + 1);
      const href = end > 0 ? safeHref(s.slice(i + 1, end)) : null;
      if (href && !/\s/.test(s.slice(i + 1, end))) {
        push({ t: 'a', href, c: [{ t: 'text', v: s.slice(i + 1, end) }] });
        i = end + 1;
        continue;
      }
    }
    if ((ch === 'h' || ch === 'H') && !/[A-Za-z0-9]/.test(s[i - 1] ?? '')) {
      const m = s.slice(i, i + 2048).match(bare);
      if (m) {
        const url = trimUrl(m[0]);
        const href = safeHref(url);
        if (href) {
          push({ t: 'a', href, c: [{ t: 'text', v: url }] });
          i += url.length;
          continue;
        }
      }
    }
    if ((ch === '*' || ch === '_' || ch === '~') && depth < MAX_DEPTH) {
      const double = s[i + 1] === ch;
      const delim = double ? ch + ch : ch;
      const word = /[A-Za-z0-9]/;
      const opens = s[i + delim.length] !== undefined && !/\s/.test(s[i + delim.length]) && (ch !== '_' || !word.test(s[i - 1] ?? ''));
      if (opens && (ch !== '~' || double)) {
        const end = find(delim, i + delim.length + 1);
        if (end > 0 && !/\s/.test(s[end - 1]) && (ch !== '_' || !word.test(s[end + delim.length] ?? ''))) {
          const t = ch === '~' ? 'del' : double ? 'strong' : 'em';
          push({ t, c: inline(s.slice(i + delim.length, end), depth + 1) });
          i = end + delim.length;
          continue;
        }
      }
      text += delim;
      i += delim.length;
      continue;
    }
    text += ch;
    i++;
  }
  if (text) out.push({ t: 'text', v: text });
  return out;
}

function closingParen(s: string, from: number): number {
  let open = 0;
  for (let i = from; i < s.length && i < from + 2048; i++) {
    if (s[i] === '(') open++;
    else if (s[i] === ')') {
      if (open === 0) return i;
      open--;
    }
  }
  return -1;
}

function trimUrl(url: string): string {
  let out = url.replace(/[.,;:!?'"*_~\]]+$/, '');
  while (out.endsWith(')') && out.split('(').length < out.split(')').length) out = out.slice(0, -1);
  return out;
}
