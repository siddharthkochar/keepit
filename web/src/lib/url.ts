/** True when the whole text is one web address that can be saved. */
export function isUrl(text: string): boolean {
  const t = text.trim();
  if (!/^https?:\/\/\S+$/i.test(t)) return false;
  try {
    return new URL(t).hostname !== '';
  } catch {
    return false;
  }
}

export function siteOf(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./, '');
  } catch {
    return '';
  }
}

export function shortUrl(url: string): string {
  return url.replace(/^https?:\/\/(www\.)?/i, '').replace(/\/$/, '');
}

/** Only web addresses may be opened as links. */
export function webLink(url: string): string | null {
  return /^https?:\/\//i.test(url) ? url : null;
}
