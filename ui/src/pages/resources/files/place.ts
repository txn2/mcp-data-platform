import { readable } from "@/lib/addressWords";
import { fromAddress, toAddress } from "@/lib/list";

// Where in Resources a person is, and the address of it. A library stands in
// the address as "user", "global", a persona, "project:<id>" or
// "external:<person>", so that every link that was ever sent keeps working.

/** A library and a folder of it. Without a library: the list of them all. */
export interface FilePlace {
  /** As the server names it: "mine", "shared", "global", "persona:analyst", "project:p1", "user:ann@example.com", or a group of them. */
  library: string;
  path: string;
}

/** Groups of libraries. They hold no files of their own. */
export const GROUPS = ["projects", "outside", "colleagues"] as const;
export const isGroup = (library: string) => (GROUPS as readonly string[]).includes(library);

const START = "mine";
const AT = "lib";
const WORDS: Record<string, string> = { all: "", user: "mine", "shared-with-me": "shared", global: "global", ...Object.fromEntries(GROUPS.map((g) => [g, g])) };
const PERSON = /^(person|external):/;

export const TOP: FilePlace = { library: "", path: "" };

function libraryIn(word: string): string {
  if (word in WORDS) return WORDS[word]!;
  if (PERSON.test(word)) return word.replace(PERSON, "user:");
  return /^(project|persona):/.test(word) ? word : `persona:${word}`;
}

function wordOf(library: string): string {
  const known = Object.entries(WORDS).find(([, l]) => l === library);
  if (known) return known[0];
  if (library.startsWith("user:")) return library.replace("user:", "external:");
  const persona = library.replace(/^persona:/, "");
  // A persona may be called what a library or a group is called.
  return persona in WORDS || persona.includes(":") ? library : persona;
}

const partsOf = (path: string) => path.split("/").map(readable).filter(Boolean);

/** The files of one library alone, such as a project's. Its folders stand right after its address. */
export interface Home {
  base: string;
  library?: string;
}

export function readPlace(location: string, { base, library }: Home): FilePlace {
  const route = location.split(/[?#]/)[0]!;
  const under = route.startsWith(`${base}/`) ? partsOf(route.slice(base.length + 1)) : [];
  if (library !== undefined) return { library, path: under.join("/") };
  const [at, word, ...folders] = under;
  if (at !== AT || !word) return { library: START, path: "" };
  return { library: libraryIn(word), path: folders.join("/") };
}

export function placeHref({ library, path }: FilePlace, { base, library: only }: Home): string {
  const folders = path ? path.split("/") : [];
  if (only !== undefined) return [base, ...folders.map(encodeURIComponent)].join("/");
  if (library === START && !path) return base;
  return [base, AT, ...[wordOf(library), ...folders].map(encodeURIComponent)].join("/");
}

/** What the older addresses called an order. */
const ORDERS: Record<string, string> = { updated: "-changed", updated_asc: "changed", name_desc: "-name", size_desc: "-size", last_read: "" };

/** An address with the words of today: its tag, project, order and where it looks. */
export function readQuery(location: string): string {
  const [, route = "", search = "", hash = ""] = /^([^?#]*)(\?[^#]*)?(#.*)?$/.exec(location) ?? [];
  const query = new URLSearchParams(search);
  const move = (from: string, to: string, as: (v: string) => string = (v) => v) => {
    const value = query.get(from);
    if (value === null) return;
    query.delete(from);
    if (as(value)) query.set(to, as(value));
  };
  const whole = query.get("sub") !== "0";
  query.delete("sub");
  move("tag", "f.tag");
  move("project", "f.project", (v) => (whole || v === "none" ? v : `only:${v}`));
  move("within", "in", (v) => (v === "1" ? "folder" : ""));
  const sort = query.get("sort");
  if (sort !== null && sort in ORDERS) move("sort", "sort", (v) => ORDERS[v]!);
  return `${route}${query.size ? `?${query}` : ""}${hash}`;
}

/** Where a search looks: in every library, in this one, or in this folder. */
export type LookIn = "all" | "library" | "folder";

/** What was shared, and what people from outside sent, is looked through first. */
const NEAR = /^(shared|outside|colleagues|projects|user:.*)$/;

export function readLook(location: string, { library }: FilePlace, only = false): LookIn {
  const asked = new URLSearchParams(location.split("#")[0]!.split("?")[1]).get("in");
  if (only) return asked === "folder" ? "folder" : "library";
  if (asked === "all" || asked === "library" || asked === "folder") return library ? asked : "all";
  return NEAR.test(library) ? "library" : "all";
}

export function withLook(location: string, look: LookIn): string {
  const [route = "", search = ""] = location.split("#")[0]!.split("?");
  const query = new URLSearchParams(search);
  query.set("in", look);
  query.delete("page");
  return `${route}?${query}`;
}

/** The part of an address that says how things are drawn, for the way to another folder. */
export function keptLook(search: string): string {
  const { layout, flipped, sort } = fromAddress(search);
  return toAddress({ q: "", filters: {}, sort, flipped, page: 1, layout, view: null });
}

export const parentOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));
export const nameOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
export const joinPath = (path: string, name: string) => (path ? `${path}/${name}` : name);
export const isUnder = (path: string, folder: string) => folder === "" || path === folder || path.startsWith(`${folder}/`);

/** How many folders deep files can be kept. */
export const DEEPEST = 8;
export const depthOf = (path: string) => (path ? path.split("/").length : 0);
