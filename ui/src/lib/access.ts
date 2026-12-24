import { finds } from "@/lib/picker";
import { plural } from "@/lib/values";

/** What someone may do, the one that may do most first in its list. */
export interface AccessRole {
  value: string;
  label: string;
  /** What it lets them do, said before it is chosen. */
  help: string;
  /** Lets them change the thing, and not only open it. */
  changes?: boolean;
  /** Someone added by name must always have this one. "a lead" */
  needed?: string;
}

/** One entry of who can open something. */
export interface Access {
  id: string;
  kind: "person" | "persona" | "guest" | "invited";
  name?: string;
  email?: string;
  /** How many people have the persona. */
  people?: number;
  role: string;
  you?: boolean;
  owner?: boolean;
  /** Set when it comes from somewhere else: "the project", "Retail". It is changed there. */
  via?: { what: string; name: string; href: string; onOpen?: () => void };
}

export const nameOf = (a: Pick<Access, "name" | "email" | "you">): string => (a.you ? "You" : a.name || a.email || "Someone");

/** A name of its own direction, so it does not turn the sentence around it. */
const apart = (name: string) => `\u2068${name}\u2069`;

const listOf = (names: string[]) => (names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`);

const MOST_NAMES = 3;

function everyone(personas: Access[]): string {
  if (personas.length === 0) return "";
  if (personas.length > MOST_NAMES) return `everyone with one of ${personas.length} personas`;
  return `everyone with the persona ${listOf(personas.map((p) => apart(nameOf(p))))}`;
}

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const both = (...parts: string[]) => capital(parts.filter(Boolean).join(" and "));

/** One entry for each: what is added here counts before what comes from somewhere else. */
function once(list: Access[]): Access[] {
  const by = new Map<string, Access>();
  for (const a of list) {
    const had = by.get(a.id);
    if (!had || (had.via && !a.via)) by.set(a.id, a);
  }
  return [...by.values()];
}

function peopleWhoChange(may: Access[], all: number, onlyPeople: boolean): string {
  if (may.length === 0) return "";
  if (may.length === 1) return may[0]!.you ? "you" : apart(nameOf(may[0]!));
  return onlyPeople && may.length === all ? "all of them" : `${may.length.toLocaleString("en-US")} people`;
}

export interface Answer {
  opens: string;
  /** Empty when the first sentence said it already. */
  changes: string;
}

/**
 * Who can open it and who can change it, as two sentences. `anyone` is set
 * where it is open to more than the list: "Anyone with an account here".
 */
export function sayAccess(list: Access[], roles: AccessRole[], what: string, anyone?: string): Answer {
  const all = once(list);
  const personas = all.filter((a) => a.kind === "persona");
  const people = all.filter((a) => a.kind !== "persona");
  const may = (a: Access) => Boolean(roles.find((r) => r.value === a.role)?.changes);
  const onlyYou = personas.length === 0 && people.length === 1 && Boolean(people[0]!.you);
  const who = both(peopleWhoChange(people.filter(may), people.length, personas.length === 0), everyone(personas.filter(may)));
  const changes = who ? `${who} can change it.` : "";
  if (anyone) return { opens: `${anyone} can open ${what}.`, changes: onlyYou ? "Only you can change it." : changes };
  if (onlyYou) return { opens: `Only you can open ${what}.`, changes: "" };
  if (all.length === 0) return { opens: `Nobody can open ${what} yet.`, changes: "" };
  return { opens: `${both(people.length ? plural(people.length, "person", "people") : "", everyone(personas))} can open ${what}.`, changes };
}

/** The only person added here by name with the role that must stay. */
export function isLast(list: Access[], a: Access, roles: AccessRole[]): boolean {
  const needed = roles.find((r) => r.needed)?.value;
  if (!needed || a.role !== needed || a.via || a.kind === "persona") return false;
  return list.filter((x) => x.role === needed && !x.via && x.kind !== "persona").length === 1;
}

/** Whether a word typed over the list finds this one, by name, address or role. */
export const hasWord = (a: Access, roles: AccessRole[], text: string): boolean =>
  finds({ id: a.id, name: a.name || a.email || "", email: a.email, words: `${a.you ? "you " : ""}${roles.find((r) => r.value === a.role)?.label ?? ""}` }, text);

/** Who a reader who cannot change it may ask: "That is Priya Shah.", "They are Priya Shah and Alex Rivera." */
export function whoToAsk(list: Access[], roles: AccessRole[]): string {
  const top = roles[0]?.value;
  const names = [...new Set(list.filter((a) => a.role === top).map((a) => apart(nameOf(a))))];
  if (names.length === 0) return "";
  if (names.length > MOST_NAMES) return `They are ${names.slice(0, MOST_NAMES).join(", ")} and ${names.length - MOST_NAMES} more.`;
  return names.length === 1 ? `That is ${names[0]}.` : `They are ${listOf(names)}.`;
}

/** Why someone can open something: "Everyone in the persona", "Analyst". */
export interface AccessReason {
  what: string;
  name: string;
  href?: string;
  onOpen?: () => void;
}
