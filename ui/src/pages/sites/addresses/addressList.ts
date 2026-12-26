import { csvOf } from "../csv";
import type { AddressCheck, AddressResult, CheckedAddress } from "@/api/sites/addresses";

// Reading a pasted list while it is typed, and what is said of each address.

export const MOST = 5000;

const isSitemap = (text: string) => /<loc>/i.test(text);

function linesOf(text: string): string[] {
  if (isSitemap(text)) return [...text.matchAll(/<loc>\s*([^<]+?)\s*<\/loc>/gi)].map((m) => m[1]!);
  return text.split(/\r?\n/).map((l) => l.trim()).filter((l) => l !== "" && !l.startsWith("#"));
}

const isAddress = (line: string) => line.startsWith("/") || /^https?:\/\/[^/?#\s]+/i.test(line);

export interface Read {
  addresses: number;
  /** Lines that are in the list twice. */
  twice: number;
  /** Lines that are not an address. */
  wrong: number;
  full: boolean;
  sitemap: boolean;
}

export function readList(text: string): Read {
  const lines = linesOf(text);
  const once = [...new Set(lines)];
  return { addresses: once.length, twice: lines.length - once.length, wrong: once.filter((l) => !isAddress(l)).length, full: once.some((l) => /^http/i.test(l)), sitemap: isSitemap(text) };
}

export const KINDS: { result: AddressResult; word: string }[] = [
  { result: "not_found", word: "Not found" },
  { result: "unreadable", word: "Could not be checked" },
  { result: "invalid", word: "Not an address" },
  { result: "offline", word: "Offline" },
  { result: "redirect", word: "Redirects" },
  { result: "file", word: "Files" },
  { result: "endpoint", word: "Answered by an application or a form" },
  { result: "page", word: "Pages" },
];

const SAID: Record<AddressResult, (a: CheckedAddress) => string> = {
  not_found: () => "Not found (404)",
  redirect: (a) => `Redirects to ${a.target ?? "another address"}${a.status ? ` (${a.status})` : ""}`,
  unreadable: (a) => (a.folder ? `The folder “${a.folder}” in Resources did not answer` : "The file could not be read just now"),
  invalid: () => "An address starts with / or https://",
  offline: () => "Visitors see that the site is offline",
  endpoint: () => "An application or a form answers it",
  file: (a) => a.content_type?.split(";")[0] ?? "File",
  page: () => "Page",
};
export const sayResult = (a: CheckedAddress): string => SAID[a.result](a);

/** The addresses of a check as a table for a spreadsheet. */
export const asCSV = (check: AddressCheck, added: Record<string, string>): string =>
  csvOf([
    ["Address", "Result", "Status", "Leads to", "Similar page"],
    ...check.items.map((a) => [a.address, KINDS.find((k) => k.result === a.result)?.word ?? a.result, a.status ? String(a.status) : "", added[a.address] ?? a.target ?? "", a.similar ?? ""]),
  ]);

/** Adding a redirect takes effect in the next release of dev. */
export const isOpen = (a: CheckedAddress, added: Record<string, string>) => a.result === "not_found" && added[a.address] === undefined;
