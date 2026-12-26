// The start of the addresses at which a site shows a folder, "/photos/".

const LONGEST = 512;

/** "/photos/" for "photos" and "/photos". */
export const cleanPrefix = (text: string) => `/${text.trim().replace(/^\/+|\/+$/g, "")}/`;

/** Why a folder cannot be shown at an address, or "". */
export function prefixProblem(text: string, taken: string[]): string {
  if (!text.trim()) return "";
  const p = cleanPrefix(text);
  if (p === "//") return "Type a name after the slash, such as /photos/.";
  if (/\s/.test(p)) return "An address cannot contain spaces. Use a dash.";
  if (p.startsWith("/_")) return "An address cannot start with /_.";
  if (p.startsWith("/.well-known/")) return "The site needs /.well-known/ for other purposes. Choose another address.";
  if (/\/\.|\\|\/\//.test(p)) return "Use letters, numbers, dashes and single slashes.";
  if (new Blob([p]).size > LONGEST) return "The address can have up to 512 characters.";
  return taken.includes(p) ? `${p} shows another folder already. Choose another address.` : "";
}
