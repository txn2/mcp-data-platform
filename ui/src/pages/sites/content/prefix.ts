// The start of the addresses at which a site shows a folder, "/photos/".

const LONGEST = 512;

/** "/photos/" for "photos" and "/photos". */
export const cleanPrefix = (text: string) => `/${text.trim().replace(/^\/+|\/+$/g, "")}/`;

/** Why a folder cannot be shown at an address, or "". */
export function prefixProblem(text: string, taken: string[]): string {
  if (!text.trim()) return "";
  const p = cleanPrefix(text);
  if (p === "//") return "Enter a name after the slash, such as /photos/.";
  if (/\s/.test(p)) return "The address cannot contain spaces. Use hyphens instead.";
  if (p.startsWith("/_")) return "The address cannot start with /_.";
  if (p.startsWith("/.well-known/")) return "The address /.well-known/ is reserved. Choose another address.";
  if (/\/\.|\\|\/\//.test(p)) return "Use only letters, numbers, hyphens and single slashes.";
  if (new Blob([p]).size > LONGEST) return "The address can have up to 512 characters.";
  return taken.includes(p) ? `${p} is already used by another folder. Choose another address.` : "";
}
