/** Where a tag stands in a document: from its "<" to after its ">". */
export interface TagPlace {
  start: number;
  end: number;
}

/**
 * The first `<name ...>` at or after `from`, or null.
 *
 * It asks for the ">" once. A pattern such as /<name\b[^>]*>/ asks again for
 * every "<name" that has none, which in a document of many megabytes (#3704)
 * holds the page up for minutes.
 */
export function openTag(content: string, name: string, from = 0): TagPlace | null {
  const start = new RegExp(`<${name}\\b`, "gi");
  start.lastIndex = from;
  const found = start.exec(content);
  if (!found) return null;
  const close = content.indexOf(">", start.lastIndex);
  return close < 0 ? null : { start: found.index, end: close + 1 };
}

/**
 * content with `what` as early as the document allows: first in <head>, else in
 * a head of its own at the start of <html>, else after the doctype, else first.
 */
export function firstInHead(content: string, what: string): string {
  const head = openTag(content, "head");
  if (head) return insertAt(content, head.end, what);
  const html = openTag(content, "html");
  if (html) return insertAt(content, html.end, `<head>${what}</head>`);
  const doctype = /^\s*<!doctype[^>]*>/i.exec(content);
  return doctype ? insertAt(content, doctype[0].length, what) : what + content;
}

const insertAt = (s: string, at: number, what: string) => s.slice(0, at) + what + s.slice(at);
