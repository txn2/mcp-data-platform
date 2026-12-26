import type { SiteEnvironment } from "@/api/sites/site";

// What the pages of a site say in the same words, and where they lead.

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

export const toSite = (site: string, rest = "") => `/sites/${encodeURIComponent(site)}${rest}`;
/** One of dev's files, to change. A new one has a page of its own. */
export const toFile = (site: string, path: string, fresh = false) => toSite(site, `/${fresh ? "newfile" : "file"}/${encodeURIComponent(path)}`);
export const toRelease = (site: string, number: number, rest = "") => toSite(site, `/releases/${number}${rest}`);

/** "stores.example.com" for "https://stores.example.com/". */
export const bareAddress = (address: string) => address.replace(/^https?:\/\//, "").replace(/\/$/, "");

/** What stands behind "“". Prod last, dev first: the order of the site. */
export const environmentNames = (list: Pick<SiteEnvironment, "name">[]) => list.map((e) => e.name);

export const NAME_MAX = 57;
export const DESCRIPTION_MAX = 2000;
export const NOTE_MAX = 1900;

export const quoted = (name: string) => `“${name}”`;

/** An email address stays as it is, also where a sentence starts with it. */
export const asSentence = (words: string) => (/^\S+@/.test(words) ? words : words.charAt(0).toUpperCase() + words.slice(1));

/** The words of an error, as the server wrote them for a person. */
export const wordsOf = (e: unknown) => (e instanceof Error && e.message ? asSentence(e.message) : "The server did not respond. Try again.");

/** The line an address asks for, as in "?line=14", or 0. */
export const lineOf = (location: string) => Number(new URLSearchParams(location.split("#")[0]!.split("?")[1] ?? "").get("line")) || 0;

export const sayDelay = (seconds: number) => (seconds === 60 ? "1 minute" : `${seconds} seconds`);
