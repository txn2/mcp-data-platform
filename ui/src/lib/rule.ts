import type { ReactNode } from "react";

import { matcher, readPattern, within } from "./rulePattern";
import { plural } from "./values";

// What a list of rules does to the things it is about (#3271). Rules have no
// order: one that denies always wins.

export type RuleEffect = "allow" | "deny";

export interface Rule {
  effect: RuleEffect;
  pattern: string;
}

/** One thing the rules let through or keep out. */
export interface RuleItem {
  /** The name a pattern is compared with. */
  id: string;
  detail?: string;
  /** Items of one group follow each other. */
  group?: string;
}

/** What the rules are about, and how the platform reads them. */
export interface RuleKind {
  word: [one: string, many: string];
  /** Everything is let through until a rule leaves it out. There is nothing to allow then. */
  open?: boolean;
  /** The platform compares whole parts between dots from the start of a name, and knows no wildcards. */
  starts?: boolean;
  /** The two states of an item: "Can use" and "Cannot use". */
  yes: string;
  no: string;
  /** The result in a sentence: "This persona can use 14 of 62 tools." */
  says: (n: number, all: number) => ReactNode;
  /** What holds without a rule, and which one wins. */
  how: string;
  /** A pattern of this kind, shown in the empty box. */
  example: string;
  /** What that pattern covers. */
  help: ReactNode;
}

/** A ready-made list to begin with. */
export interface RuleSet {
  name: string;
  /** What it lets somebody do, in a sentence. */
  about: string;
  rules: Rule[];
}

export const keyOf = (rule: Rule) => `${rule.effect} ${rule.pattern}`;

const sameRule = (a: Rule, b: Rule) => a.effect === b.effect && a.pattern === b.pattern;
export const holds = (rules: Rule[], rule: Rule) => rules.some((r) => sameRule(r, rule));
export const sameRules = (a: Rule[], b: Rule[]) => a.length === b.length && a.every((r) => holds(b, r));

/** A pattern without anything that stands for something else. */
export const isPlain = (pattern: string) => !/[*?[\\]/.test(pattern);

export function testFor(kind: RuleKind, pattern: string): (id: string) => boolean {
  if (!kind.starts) return matcher(pattern);
  return (id) => id === pattern || id.startsWith(`${pattern}.`);
}

function wrongStart(pattern: string, example: string): string {
  if (/[*?[]/.test(pattern)) return `Wildcards (*) are not supported here. Enter the start of the name, such as ${example}.`;
  if (/^\.|\.$|\.\./.test(pattern)) return `Separate the parts with a single dot, such as ${example}.`;
  return "";
}

/** Why this cannot be a rule, or "". */
export function wrongPattern(kind: RuleKind, pattern: string): string {
  const start = kind.starts ? wrongStart(pattern, kind.example) : "";
  if (start) return start;
  if (/\s|,/.test(pattern)) return `Names cannot contain spaces or commas. Add one ${kind.starts ? "name" : "pattern"} at a time, such as ${kind.example}.`;
  return kind.starts ? "" : (readPattern(pattern).wrong ?? "");
}

/** A rule with the items it matches. */
export interface RuleHits {
  rule: Rule;
  ids: Set<string>;
}

export const hitsOf = (kind: RuleKind, rules: Rule[], items: RuleItem[]): RuleHits[] =>
  rules.map((rule) => {
    const test = testFor(kind, rule.pattern);
    return { rule, ids: new Set(items.filter((i) => test(i.id)).map((i) => i.id)) };
  });

export interface Decision {
  ok: boolean;
  /** The rule that decided. Without one, what holds for everything did. */
  by?: Rule;
}

const firstFor = (hits: RuleHits[], effect: RuleEffect, id: string) => hits.find((h) => h.rule.effect === effect && h.ids.has(id))?.rule;

export function decide(kind: RuleKind, hits: RuleHits[], id: string): Decision {
  const denied = firstFor(hits, "deny", id);
  if (denied) return { ok: false, by: denied };
  const allowed = firstFor(hits, "allow", id);
  return allowed ? { ok: true, by: allowed } : { ok: Boolean(kind.open) };
}

export interface RuleChange {
  opens: RuleItem[];
  closes: RuleItem[];
}

export function changeOf(kind: RuleKind, was: RuleHits[], now: RuleHits[], items: RuleItem[]): RuleChange {
  const change: RuleChange = { opens: [], closes: [] };
  for (const item of items) {
    const before = decide(kind, was, item.id).ok;
    if (decide(kind, now, item.id).ok === before) continue;
    (before ? change.closes : change.opens).push(item);
  }
  return change;
}

/** `wide` makes `narrow` needless, and not the other way round. */
function makesNeedless(kind: RuleKind, wide: string, narrow: string): boolean {
  if (kind.starts) return narrow.startsWith(`${wide}.`);
  return wide !== narrow && within(wide, narrow) && !within(narrow, wide);
}

export type RuleFlag = "no-effect" | "all-denied" | "covered" | "none" | "every";

export interface RuleFacts {
  matched: RuleItem[];
  flag?: RuleFlag;
  /** The flag in words. */
  note: string;
}

interface Beside {
  matched: RuleItem[];
  rest: RuleHits[];
}

const nothingToDeny = (kind: RuleKind, { matched, rest }: Beside) => !kind.open && matched.length > 0 && !matched.some((i) => firstFor(rest, "allow", i.id));
const nothingToAllow = ({ matched, rest }: Beside) => matched.length > 0 && matched.every((i) => firstFor(rest, "deny", i.id));

function flagOf(kind: RuleKind, own: Rule, beside: Beside, all: number): { flag?: RuleFlag; by?: Rule } {
  const { matched, rest } = beside;
  const by = rest.find((h) => h.rule.effect === own.effect && makesNeedless(kind, h.rule.pattern, own.pattern))?.rule;
  if (own.effect === "allow" && nothingToAllow(beside)) return { flag: "all-denied" };
  if (by) return { flag: "covered", by };
  if (own.effect === "deny" && nothingToDeny(kind, beside)) return { flag: "no-effect" };
  if (!matched.length) return { flag: "none" };
  return matched.length === all && all > 1 ? { flag: "every" } : {};
}

/** What one rule matches beside the others, and anything odd about it. */
export function factsOf(kind: RuleKind, hits: RuleHits[], own: RuleHits, items: RuleItem[]): RuleFacts {
  const matched = items.filter((i) => own.ids.has(i.id));
  const { flag, by } = flagOf(kind, own.rule, { matched, rest: hits.filter((h) => h.rule !== own.rule) }, items.length);
  const say: Record<RuleFlag, string> = {
    "no-effect": `Has no effect: ${matched.length === 1 ? "access is" : "access to them is"} already denied`,
    "all-denied": "Has no effect: all matches are already denied",
    covered: `Already covered by ${by?.pattern}`,
    none: `No matching ${kind.word[1]} at the moment`,
    every: `Matches every ${kind.word[0]}`,
  };
  return { matched, flag, note: flag ? say[flag] : "" };
}

/** What adding a rule would do. */
export function tryRule(kind: RuleKind, hits: RuleHits[], rule: Rule, items: RuleItem[]) {
  const [own] = hitsOf(kind, [rule], items) as [RuleHits];
  const now = [...hits, own];
  const facts = factsOf(kind, now, own, items);
  return { ...facts, ...changeOf(kind, hits, now, items), had: hits.some((h) => sameRule(h.rule, rule)) };
}

/** Every rule that keeps this one out. */
export const inTheWay = (hits: RuleHits[], id: string): Rule[] => hits.filter((h) => h.rule.effect === "deny" && h.ids.has(id)).map((h) => h.rule);

/** The rules with those in the way gone, and one of its own if it is still closed. */
export function letIn(kind: RuleKind, hits: RuleHits[], id: string): Rule[] {
  const gone = inTheWay(hits, id);
  const rest = hits.filter((h) => !gone.includes(h.rule));
  const rules = rest.map((h) => h.rule);
  return decide(kind, rest, id).ok ? rules : [...rules, { effect: "allow", pattern: id }];
}

export type OwnRule = RuleEffect | "";

export const ownRule = (rules: Rule[], id: string): OwnRule => {
  const own = rules.filter((r) => r.pattern === id);
  return own.find((r) => r.effect === "deny")?.effect ?? own[0]?.effect ?? "";
};

/** The rules after this item was given a rule of its own, or none. Null when others keep it out, which is to be asked first. */
export function withOwn(kind: RuleKind, rules: Rule[], hits: RuleHits[], id: string, effect: OwnRule): Rule[] | null {
  const wanted = effect === "allow" || (effect === "" && kind.open);
  if (wanted && inTheWay(hits, id).some((r) => r.pattern !== id)) return null;
  if (effect === "deny" && kind.open && !decide(kind, hits, id).ok) return rules;
  const rest = rules.filter((r) => r.pattern !== id);
  return effect ? [...rest, { effect, pattern: id }] : rest;
}

/** Takes back the step from `was` to `now`, and keeps what was done after it. */
export const undoing = (was: Rule[], now: Rule[]) => (rules: Rule[]): Rule[] => [
  ...was.filter((r) => !holds(now, r) || holds(rules, r)),
  ...rules.filter((r) => !holds(now, r) && !holds(was, r)),
];

/** "trino_query, trino_browse and 2 more" */
export function sayItems(items: RuleItem[], most: number): string {
  const names = items.slice(0, most).map((i) => i.id).join(", ");
  return items.length > most ? `${names} and ${(items.length - most).toLocaleString("en-US")} more` : names;
}

export const countOf = (kind: RuleKind, n: number) => plural(n, ...kind.word);
