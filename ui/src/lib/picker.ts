import type { LucideIcon } from "lucide-react";

import { plural } from "@/lib/values";

/** One thing a picker offers. */
export interface PickItem {
  id: string;
  name: string;
  /** What tells it apart from its neighbors: an address, a kind, where it is. */
  detail?: string;
  group?: string;
  /** Other words that find it. Never shown. */
  words?: string;
  /** Set for a person, whose picture is drawn. */
  email?: string;
  icon?: LucideIcon;
  /** A word beside the detail, such as "External". */
  mark?: string;
  /** Why it cannot be chosen. */
  reason?: string;
  /** More about it, shown while it is the one the arrows are on. */
  more?: string;
  /** What is wrong with it since it was chosen, to follow its name: "has left". */
  trouble?: string;
  /** The trouble asks nothing of the reader. */
  minor?: boolean;
  /** Set on a value the portal did not know before: "New". */
  fresh?: string;
}

/** What a search found. `total` is how many there are when `items` is a part of them. */
export interface Found {
  items: PickItem[];
  total?: number;
}

/** Where a picker's choices come from. Give `items`, or `search`, or `items` with `onSearch`. */
export interface PickSource {
  /** What one is called, and several: ["tag", "tags"]. */
  word: [string, string];
  placeholder: string;
  /** Everything there is, filtered here. With `onSearch`, what the last search found. */
  items?: PickItem[];
  /** How many there are when `items` is a part of them. */
  total?: number;
  loading?: boolean;
  failed?: boolean;
  onRetry?: () => void;
  /** Told what is typed, for a page that asks the server through a hook. */
  onSearch?: (text: string) => void;
  /** Asks the server. "" is for the start of the whole list. `partly` shows what
   * is there already while the rest is on its way: later items go after them. */
  search?: (text: string, signal: AbortSignal, partly?: (found: Found) => void) => Promise<Found>;
  /** Always lists by group, the groups in the order of their first item. */
  grouped?: boolean;
  /** Identifiers to put first, before anything is typed. */
  recent?: string[];
  recentTitle?: string;
  /** Makes a value the portal does not know, or null where the text is not one.
   * Where the list may hold it too, such as an address, both have the same id. */
  accept?: (text: string) => PickItem | null;
  /** Makes a new one with this name, such as a tag. */
  create?: { label: string; make: (name: string) => PickItem | null };
  /** Names have no spaces, so a space separates two that are pasted. */
  oneWord?: boolean;
  /** Says what else can be typed. */
  hint?: string;
  /** What to do when there is none at all. */
  whenEmpty?: string;
  /** A way to make one that needs a page of its own. */
  add?: { label: string; onSelect: () => void };
}

/** A line in the list: an item, or an offer to add what was typed. */
export interface Offer extends PickItem {
  adds?: string;
}

export interface Section {
  title: string;
  offers: Offer[];
  /** How many there are, when not all are listed. */
  total: number;
}

const LISTED = 30;
const NEAR = 2;

/** Over names that are close to what was typed, when none has it. */
export const NEAR_TITLE = "Did you mean";

/** Text as it is compared: no case and no accents. */
export const plain = (text: string) => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().trim();

const wordsOf = (text: string) => plain(text).split(/\s+/).filter(Boolean);
const escaped = (word: string) => word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const startsWord = (text: string, word: string) => new RegExp(`(^|[^\\p{L}\\p{N}])${escaped(word)}`, "u").test(text);

/** "Name <address>" and a mailto: link become the address; spaces are evened out. */
export const tidy = (text: string) =>
  (/<([^<>]+)>\s*$/.exec(text)?.[1] ?? text).replace(/^\s*mailto:/i, "").replace(/\s+/g, " ").trim();

/** Every word is somewhere in the name, or starts a word in what stands below it. */
export function finds(item: PickItem, text: string): boolean {
  const name = plain(item.name);
  const rest = plain([item.detail, item.mark, item.email, item.words].filter(Boolean).join(" "));
  return wordsOf(text).every((w) => name.includes(w) || startsWord(rest, w));
}

/** The text is exactly this one's name or address. */
export const isSame = (item: PickItem, text: string) => {
  const t = plain(text);
  return t !== "" && (plain(item.name) === t || (item.email !== undefined && plain(item.email) === t));
};

export interface Piece {
  text: string;
  hit: boolean;
}

/** Cuts a text where the typed words are in it. `starts` marks only the start of a word. */
export function pieces(text: string, typed: string, starts = false): Piece[] {
  const words = typed.trim().split(/\s+/).filter(Boolean).map(escaped);
  if (!words.length) return [{ text, hit: false }];
  const find = new RegExp(`${starts ? "(?<![\\p{L}\\p{N}])" : ""}(${words.join("|")})`, "giu");
  return text.split(find).map((part, i) => ({ text: part, hit: i % 2 === 1 })).filter((p) => p.text !== "");
}

function rank(item: PickItem, text: string): number {
  if (isSame(item, text)) return -1;
  const name = plain(item.name);
  const typed = plain(text);
  const at = name.startsWith(typed) ? 1 : name.includes(typed) ? 2 : 3;
  return at + (item.reason ? 4 : 0);
}

/** What matches, the closest first. */
export function matching(items: PickItem[], text: string): PickItem[] {
  return items
    .filter((i) => finds(i, text))
    .map((item, at) => ({ item, at, rank: rank(item, text) }))
    .sort((a, b) => a.rank - b.rank || a.item.name.length - b.item.name.length || a.at - b.at)
    .map((x) => x.item);
}

/** How many letters differ, up to `NEAR`. */
function isNear(a: string, b: string): boolean {
  if (a.length < 4 || Math.abs(a.length - b.length) > NEAR) return false;
  let above = Array.from({ length: b.length + 1 }, (_, i) => i);
  for (let i = 1; i <= a.length; i++) {
    const row = [i];
    for (let j = 1; j <= b.length; j++) {
      row[j] = Math.min(above[j]! + 1, row[j - 1]! + 1, above[j - 1]! + (a[i - 1] === b[j - 1] ? 0 : 1));
    }
    above = row;
  }
  return above[b.length]! <= NEAR;
}

/** Up to three names a slip of the finger away. */
export const guesses = (items: PickItem[], text: string) =>
  items.filter((i) => !i.reason && isNear(plain(text), plain(i.name))).slice(0, 3);

/** A value made from what was typed, where the source allows one. */
export const makes = (source: PickSource, text: string): PickItem | null => {
  const t = tidy(text);
  return t ? (source.accept?.(t) ?? source.create?.make(t) ?? null) : null;
};

function offerToAdd(source: PickSource, text: string): Offer | null {
  const accepted = source.accept?.(text);
  if (accepted) return { ...accepted, adds: `Add ${accepted.name}` };
  const made = source.create?.make(text);
  return made ? { ...made, adds: `${source.create!.label} “${made.name}”` } : null;
}

const everything = (source: PickSource) => (source.word[0] === "item" ? "All" : `Every ${source.word[0]}`);

function recentOf(source: PickSource, items: PickItem[]): PickItem[] {
  return (source.recent ?? []).map((id) => items.find((i) => i.id === id)).filter((i): i is PickItem => i !== undefined);
}

function byGroup(items: PickItem[]): [string, PickItem[]][] {
  const groups = new Map<string, PickItem[]>();
  for (const i of items) {
    const g = i.group ?? "";
    const list = groups.get(g);
    if (list) list.push(i);
    else groups.set(g, [i]);
  }
  return [...groups];
}

const MOST_GROUPS = 6;

const inGroups = (items: PickItem[]): Section[] => byGroup(items).map(([title, offers]) => ({ title, offers, total: offers.length }));

/** Before anything is typed: used recently, then the rest by group, a few of each. */
function atRest(source: PickSource, items: PickItem[], total: number): Section[] {
  const recent = recentOf(source, items);
  const rest = items.filter((i) => !recent.includes(i));
  const groups = byGroup(rest);
  const title = recent.length ? everything(source) : "";
  const top: Section[] = recent.length ? [{ title: source.recentTitle ?? "Recently used", offers: recent, total: recent.length }] : [];
  if (groups.length === 0) return top;
  if (source.grouped) return [...top, ...inGroups(rest)];
  // Too many groups to show some of each: one list, and Browse for the groups.
  if (groups.length > MOST_GROUPS) return [...top, { title: everything(source), offers: rest.slice(0, 12), total: total - recent.length }];
  if (groups.length === 1) return [...top, { title: groups[0]![0] || title, offers: rest.slice(0, 12), total: total - recent.length }];
  return [...top, ...groups.map(([g, list]) => ({ title: g || title, offers: list.slice(0, 6), total: list.length }))];
}

function foundOrNear(items: PickItem[], found: PickItem[], text: string, total: number): Section[] {
  if (found.length) return [{ title: "", offers: found.slice(0, LISTED), total }];
  const close = guesses(items, text);
  return close.length ? [{ title: NEAR_TITLE, offers: close, total: close.length }] : [];
}

/** Where the line that adds what was typed stands. A whole address means that
 * address, not someone whose own address has it in it, so it comes first. */
function withAdd(source: PickSource, text: string, add: Offer | null, rest: Section[]): Section[] {
  if (!add) return rest;
  const own: Section = { title: "", offers: [add], total: 1 };
  return source.accept?.(text) ? [own, ...rest] : [...rest, own];
}

const addUnlessFound = (source: PickSource, found: PickItem[], text: string) => (found.some((i) => isSame(i, text)) ? null : offerToAdd(source, text));

/** What the open list holds now. `server` is set when it already did the matching. */
export function listed(source: PickSource, items: PickItem[], text: string, server?: { total: number }): Section[] {
  const t = tidy(text);
  if (!t) return atRest(source, items, server?.total ?? items.length);
  const found = server ? items : matching(items, t);
  if (source.grouped && found.length) return inGroups(found);
  return withAdd(source, t, addUnlessFound(source, found, t), foundOrNear(items, found, t, server?.total ?? found.length));
}

/** Cuts pasted text into the values in it. */
export function splitPasted(text: string, source: PickSource, items: PickItem[]): string[] {
  const known = (t: string) => items.some((i) => isSame(i, tidy(t)));
  const lines = text.split(/[\n\r,;\t]+/).map((t) => t.trim()).filter(Boolean);
  const cut = lines.flatMap((line) => {
    if (!/\s/.test(line) || known(line)) return [line];
    const parts = line.split(/\s+/);
    const apart = source.oneWord || parts.every((p) => /^\S+@\S+$/.test(p)) || parts.every(known);
    return apart ? parts : [line];
  });
  return [...new Set(cut)];
}

/** Puts back what one step took out, where it was, and leaves the rest alone. */
export function putBack(now: string[], before: string[], ids: string[]): string[] {
  const out = [...now];
  for (const id of ids) {
    if (out.includes(id)) continue;
    let left = before.indexOf(id) - 1;
    while (left >= 0 && !out.includes(before[left]!)) left--;
    out.splice(left < 0 ? 0 : out.indexOf(before[left]!) + 1, 0, id);
  }
  return out;
}

/** "Up to 20 tags. Remove 2 to continue.", or "" while it is within the limit. */
export function overLimit(count: number, max: number | undefined, word: [string, string]): string {
  if (max === undefined || count <= max) return "";
  return `Up to ${plural(max, word[0], word[1])}. Remove ${count - max === 1 ? "one" : count - max} to continue.`;
}

export interface Missed {
  text: string;
  why: string;
  /** What was probably meant. */
  guess?: PickItem;
  /** Whether looking for it by hand may still find it. */
  look: boolean;
}

/** "2 were added, 1 was there already, 3 were not added" */
export function sayPasted(added: number, had: number, missed: number): string {
  const said = (n: number, rest: string) => (n ? `${n} ${n === 1 ? "was" : "were"} ${rest}` : "");
  return [said(added, "added"), said(had, "already added"), said(missed, "not added")].filter(Boolean).join(", ");
}
