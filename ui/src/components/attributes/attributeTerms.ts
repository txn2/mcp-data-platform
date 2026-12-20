import { useCallback, useEffect, useState } from "react";
import type { AttributeGroup, AttributeReason, AttributeDefinition } from "@/api/portal/hooks/attributes";
import { attributeRef, formatDay } from "./attributeFormat";

// A list's attribute filters live in its address (#3156), each as the server
// reads it: attr=<group>.<attribute>:<op>:<value>. A filtered list can be
// bookmarked and shared, and Back returns to it.

export type TermOp = "is" | "contains" | "before" | "after" | "between" | "set" | "not_set" | "id";

export interface Term {
  /** The group and attribute keys, with a dot between. */
  attribute: string;
  op: TermOp;
  value: string;
}

/** The most filters the server reads at once. */
export const MAX_TERMS = 10;

export function parseTerm(s: string): Term {
  const [attribute = "", op = "", ...rest] = s.split(":");
  return { attribute, op: op as TermOp, value: rest.join(":") };
}

export function formatTerm(t: Term): string {
  return t.value ? `${t.attribute}:${t.op}:${t.value}` : `${t.attribute}:${t.op}`;
}

/** withTerm is the filters with t added, in place of the one on the same attribute. */
export function withTerm(terms: string[], t: Term): string[] {
  const s = formatTerm(t);
  const at = terms.findIndex((x) => parseTerm(x).attribute === t.attribute);
  return at < 0 ? [...terms, s] : terms.map((x, i) => (i === at ? s : x));
}

/** withAttributeParam is a query string carrying the filters, every other parameter kept. */
export function withAttributeParam(search: string, terms: string[]): string {
  const q = new URLSearchParams(search);
  q.delete("attr");
  for (const t of terms) q.append("attr", t);
  const s = q.toString();
  return s ? `?${s}` : "";
}

const read = () => (typeof window === "undefined" ? [] : new URLSearchParams(window.location.search).getAll("attr"));

/** useAttributeParam is the filters in the address, a setter that rewrites the address in place, and a reader for a page that stays mounted while the portal moves to another address. */
export function useAttributeParam(): [string[], (terms: string[]) => void, () => void] {
  const [terms, setTerms] = useState(read);
  const reread = useCallback(() => setTerms(read()), []);
  useEffect(() => {
    window.addEventListener("popstate", reread);
    return () => window.removeEventListener("popstate", reread);
  }, [reread]);
  const set = useCallback((next: string[]) => {
    const url = window.location.pathname + withAttributeParam(window.location.search, next) + window.location.hash;
    window.history.replaceState(window.history.state, "", url);
    setTerms(next);
  }, []);
  return [terms, set, reread];
}

// What a person typed for a filter the address names by id, kept while the
// portal is open: the address never holds it.
const typedFor = new Map<string, string>();
export const rememberValue = (id: string, text: string) => typedFor.set(id, text);

export interface DefinedAttribute {
  ref: string;
  group: AttributeGroup;
  attribute: AttributeDefinition;
}

/** findAttribute is the definition a filter names. */
export function findAttribute(groups: AttributeGroup[], ref: string): DefinedAttribute | undefined {
  for (const group of groups) {
    for (const attribute of group.attributes) if (attributeRef(group.key, attribute.key) === ref) return { ref, group, attribute };
  }
  return undefined;
}

/** reasonText is the value a filter found, read off the items it found. */
function reasonText(items: Record<string, AttributeReason[]> | undefined, attribute: string): string | undefined {
  for (const reasons of Object.values(items ?? {})) {
    const text = reasons.find((r) => r.attribute === attribute && r.text)?.text;
    if (text) return text;
  }
  return undefined;
}

const optionLabel = (a: AttributeDefinition, word: string) => a.options?.find((o) => o.key === word)?.label ?? word;

/** valueWords is what a filter compares with, as a person reads it. */
function valueWords(a: AttributeDefinition, value: string): string {
  if (a.type === "date") return formatDay(value);
  if (a.type !== "choice" && a.type !== "yes_no") return value;
  return value
    .split("|")
    .map((w) => optionLabel(a, w))
    .join(" or ");
}

/** rangeWords is a range with one or both ends. */
function rangeWords(a: AttributeDefinition, value: string): string {
  const [from = "", to = ""] = value.split("..");
  const date = a.type === "date";
  if (!from) return date ? `is on or before ${valueWords(a, to)}` : `is ${valueWords(a, to)} or less`;
  if (!to) return date ? `is on or after ${valueWords(a, from)}` : `is ${valueWords(a, from)} or more`;
  return `is between ${valueWords(a, from)} and ${valueWords(a, to)}`;
}

/** termText is a filter as its chip reads: "Billing code is ACME-2041". */
export function termText(t: Term, groups: AttributeGroup[], matches?: Record<string, AttributeReason[]>): string {
  const found = findAttribute(groups, t.attribute);
  if (!found) return "A filter you can't use";
  const a = found.attribute;
  return `${a.label} ${opWords(a, t, reasonText(matches, t.attribute))}`;
}

function opWords(a: AttributeDefinition, t: Term, seen: string | undefined): string {
  switch (t.op) {
    case "set":
      return "is set";
    case "not_set":
      return "is not set";
    case "id":
      return `is ${typedFor.get(t.value) ?? seen ?? "one value"}`;
    case "contains":
      return `contains ${t.value}`;
    case "between":
      return rangeWords(a, t.value);
    case "before":
    case "after":
      return `is ${compareWord(a, t.op)} ${valueWords(a, t.value)}`;
    default:
      return `is ${valueWords(a, t.value)}`;
  }
}

/** compareWord is before and after for a date, less and more than for a number. */
export function compareWord(a: Pick<AttributeDefinition, "type">, op: "before" | "after"): string {
  if (a.type === "date") return op;
  return op === "before" ? "less than" : "more than";
}
