// What happened to one thing, told as sentences and grouped by day (#3283).

import { sayWhen } from "./values";

/** A run of words in a sentence. What was changed stands out. */
export interface SentencePart {
  text: string;
  strong?: boolean;
}

/** did`gave ${"Sam Ortiz"} the persona ${"Analyst"}`: what is filled in stands out. */
export function did(words: TemplateStringsArray, ...named: string[]): SentencePart[] {
  return words.flatMap((text, i) => [
    ...(text ? [{ text }] : []),
    ...(named[i] === undefined ? [] : [{ text: named[i], strong: true }]),
  ]);
}

export interface Actor {
  email?: string;
  name?: string;
  /** An assistant acts for the person it is named with. */
  kind?: "person" | "assistant" | "automation" | "portal";
  you?: boolean;
}

export interface HistoryEntry {
  id: string;
  at: string;
  who: Actor;
  /** What happened, without its subject: "changed the description". */
  did: SentencePart[];
  /** What it is filtered by. */
  kind: string;
  /** A word from lib/status. */
  status?: string;
  /** The reason, or where it happened. */
  why?: string;
  /** What has a value before and after: "description". */
  what?: string;
  before?: string;
  after?: string;
  /** Reads before and after when the entry is opened, where the list has not got them. */
  read?: () => Promise<{ before: string; after: string }>;
  /** Entries next to each other with the same word stand together as one line. */
  same?: string;
  /** What that line says: "started it 14 times, all done". */
  together?: (count: number) => SentencePart[];
  /** Where the entry leads. */
  opens?: { label: string; href: string; onOpen?: () => void };
}

export function actorName(who: Actor): string {
  if (who.you) return "You";
  if (who.kind === "portal") return "This portal";
  return who.name || who.email || "Unknown";
}

/** One key for one actor. A person and their assistant are two. */
export const actorKey = (who: Actor): string => `${who.kind ?? "person"}:${(who.email || who.name || "").toLowerCase()}`;

const DAY = 86_400_000;
const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

/** The heading a day stands under. */
export function dayHeading(at: Date, now: Date): string {
  // Rounded, since a day the clocks change is 23 or 25 hours long.
  const days = Math.round((midnight(now) - midnight(at)) / DAY);
  if (days === 0) return "Today";
  if (days === 1) return "Yesterday";
  const year = at.getFullYear() === now.getFullYear() ? {} : { year: "numeric" as const };
  return at.toLocaleDateString("en-US", { weekday: "long", month: "long", day: "numeric", ...year });
}

/** The hour, under its day. */
export function hourOf(at: Date, now: Date): string {
  const gone = now.getTime() - at.getTime();
  if (gone >= 0 && gone < 60_000) return sayWhen(at, now);
  return at.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
}

export interface HistoryFilter {
  words: string;
  kind: string;
  who: string;
}

const wordsOf = (text: string) => text.toLowerCase().split(/\s+/).filter(Boolean);

/** Everything an entry says, which is what Find looks in. */
function textOf(e: HistoryEntry): string {
  return [actorName(e.who), e.who.kind === "assistant" ? "with an assistant" : "", ...e.did.map((p) => p.text), e.status, e.why, e.before, e.after].filter(Boolean).join(" ").toLowerCase();
}

function fits(e: HistoryEntry, { words, kind, who }: HistoryFilter): boolean {
  if (kind && e.kind !== kind) return false;
  if (who && actorKey(e.who) !== who) return false;
  const text = words.trim() ? textOf(e) : "";
  return wordsOf(words).every((w) => text.includes(w));
}

/** One line of the list: an entry, or several that are the same. */
export interface HistoryLine {
  id: string;
  entry: HistoryEntry;
  all: HistoryEntry[];
}

const dayOf = (e: HistoryEntry) => midnight(new Date(e.at));

interface Kept {
  entry: HistoryEntry;
  /** How many that did not go well were filtered out before it. */
  hidden: number;
}

/** The entries that fit, each knowing whether a failure was left out before it. */
export function keepFitting(entries: HistoryEntry[], filter: HistoryFilter): Kept[] {
  let hidden = 0;
  const out: Kept[] = [];
  for (const entry of entries) {
    if (fits(entry, filter)) out.push({ entry, hidden });
    else if (entry.status && entry.status !== "Done") hidden++;
  }
  return out;
}

/**
 * Puts entries that repeat each other on one line. They stand together only
 * when nothing else came between them, so that "14 times, all done" is never
 * said over a failure a filter hides.
 */
export function groupRepeats(kept: Kept[]): HistoryLine[] {
  const out: HistoryLine[] = [];
  let last: Kept | undefined;
  for (const k of kept) {
    const { entry } = k;
    const repeats = last !== undefined && entry.same !== undefined && entry.same === last.entry.same && k.hidden === last.hidden
      && actorKey(entry.who) === actorKey(last.entry.who) && dayOf(entry) === dayOf(last.entry);
    if (repeats) out[out.length - 1]!.all.push(entry);
    else out.push({ id: entry.id, entry, all: [entry] });
    last = k;
  }
  return out;
}

/** The lines under their days, newest first as they came. */
export function byDay(lines: HistoryLine[], now: Date): { day: string; lines: HistoryLine[] }[] {
  const out: { day: string; lines: HistoryLine[] }[] = [];
  for (const line of lines) {
    const day = dayHeading(new Date(line.entry.at), now);
    const last = out[out.length - 1];
    if (last?.day === day) last.lines.push(line);
    else out.push({ day, lines: [line] });
  }
  return out;
}

/** Everyone who did something, each once, in the order they appear. */
export function actorsOf(entries: HistoryEntry[]): { key: string; who: Actor }[] {
  const seen = new Map<string, Actor>();
  for (const { who } of entries) {
    if (!seen.has(actorKey(who))) seen.set(actorKey(who), who);
  }
  return [...seen].map(([key, who]) => ({ key, who }));
}

/** Where the words looked for stand in a text, in order and never over each other. */
export function placesOf(text: string, words: string): { from: number; to: number }[] {
  const low = text.toLowerCase();
  // Lower case can be longer than the text, and the places would be wrong.
  if (low.length !== text.length) return [];
  const found: { from: number; to: number }[] = [];
  for (const w of wordsOf(words)) {
    for (let i = low.indexOf(w); i >= 0; i = low.indexOf(w, i + w.length)) found.push({ from: i, to: i + w.length });
  }
  found.sort((a, b) => a.from - b.from || b.to - a.to);
  return found.filter((p, i) => found.slice(0, i).every((q) => p.from >= q.to));
}

/** What putting one entry's value back also takes back: later changes of the same thing. */
export function takenBack(entries: HistoryEntry[], entry: HistoryEntry): HistoryEntry[] {
  return entries.slice(0, entries.indexOf(entry)).filter((e) => e.what !== undefined && e.what === entry.what);
}

/** A formatting action on Markdown: what it puts around the selection, or on each line. */
export interface TextFormat {
  before: string;
  after: string;
  /** Written between them when nothing is selected. */
  placeholder: string;
  line?: boolean;
}

export interface Formatted {
  text: string;
  start: number;
  end: number;
}

function formatLines(text: string, start: number, end: number, f: TextFormat): Formatted {
  const from = text.lastIndexOf("\n", start - 1) + 1;
  const lines = (text.slice(from, end) || f.placeholder).split("\n");
  const on = lines.some((l) => l.trim()) && lines.every((l) => l.startsWith(f.before) || !l.trim());
  const next = lines.map((l) => (on ? l.replace(f.before, "") : l.startsWith(f.before) ? l : f.before + l)).join("\n");
  return { text: text.slice(0, from) + next + text.slice(end), start: from, end: from + next.length };
}

/** Puts a format on text[start, end), or takes it off where it already is. */
export function applyFormat(text: string, start: number, end: number, f: TextFormat): Formatted {
  if (f.line) return formatLines(text, start, end, f);
  const already = end > start && f.after !== "" && text.slice(0, start).endsWith(f.before) && text.slice(end).startsWith(f.after);
  if (already) {
    const from = start - f.before.length;
    return { text: text.slice(0, from) + text.slice(start, end) + text.slice(end + f.after.length), start: from, end: end - f.before.length };
  }
  const inside = text.slice(start, end) || f.placeholder;
  const from = start + f.before.length;
  return { text: text.slice(0, start) + f.before + inside + f.after + text.slice(end), start: from, end: from + inside.length };
}

/** Why something was not done, to follow "It was not posted": from the server, or that the connection was lost. */
export function whyNot(error: unknown): string {
  // fetch throws a TypeError when no answer came at all.
  if (error instanceof TypeError || !(error instanceof Error) || !error.message) return "the connection was lost.";
  return /[.!?]$/.test(error.message) ? error.message : `${error.message}.`;
}

const MARKS: [RegExp, string][] = [
  [/!?\[([^\]\n]*)\]\([^)\s]*\)/g, "$1"],
  [/(\*\*|__)(?=\S)(.+?)(?<=\S)\1/g, "$2"],
  [/(^|[\s(“"])[*_](?=\S)([^*_\n]+?)(?<=\S)[*_](?=$|[\s.,;:!?)”"])/gm, "$1$2"],
  [/`([^`\n]+)`/g, "$1"],
  [/^(?:#{1,6}|>) +/gm, ""],
];

/** A message without the marks of its formatting, for a line or a quote that shows it as text. */
export const withoutMarks = (text: string): string => MARKS.reduce((said, [mark, to]) => said.replace(mark, to), text);
