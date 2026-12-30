import { useMemo } from "react";

import type { AttributeGroup, AttributeType, RowAttribute } from "@/api/portal/hooks/attributes";
import type { ListColumn } from "@/components/ui/list-columns";
import type { ListFilter } from "@/components/ui/list-filters";
import { inBase } from "@/lib/inApp";
import type { ListState } from "@/lib/list";
import { useListAddress, type OpenRow } from "@/lib/useListAddress";
import { sayValue } from "./attributeList";
import { attributeRef } from "./attributeFormat";
import { formatTerm, parseTerm, termText } from "./attributeTerms";

// The attribute filters of a list whose address and server name them
// attr=<group>.<attribute>:<op>:<value>. Within the page each is a filter of
// the list like any other, so that search, chips and views treat it as one.

const OWN = "attr:";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
type Filters = Record<string, string[]>;

const isTerm = (filter: string) => filter.startsWith(OWN);

/** What an older address of a list called one of its filters. */
export type OldNames = Record<string, (value: string, all: URLSearchParams) => [filter: string, value: string] | null>;

const split = (path: string): [route: string, query: URLSearchParams, hash: string] => {
  const [, route = "", search = "", hash = ""] = /^([^?#]*)(\?[^#]*)?(#.*)?$/.exec(path) ?? [];
  return [route, new URLSearchParams(search), hash];
};

const joined = (route: string, query: URLSearchParams, hash: string) => `${route}${query.size ? `?${query}` : ""}${hash}`;

/** The address with its attribute filters, and those with an older name, as filters of the list. */
export function readTerms(path: string, old: OldNames = {}): string {
  const [route, query, hash] = split(path);
  const out = new URLSearchParams();
  for (const [key, value] of query) {
    if (key === "attr") {
      const { attribute, ...rest } = parseTerm(value);
      out.append(`f.${OWN}${attribute}`, formatTerm({ attribute: "", ...rest }).slice(1));
      continue;
    }
    if (!old[key]) {
      out.append(key, value);
      continue;
    }
    const now = old[key](value, query);
    if (now) out.append(`f.${now[0]}`, now[1]);
  }
  return joined(route, out, hash);
}

/** The other way about: the address as a link and the server write it. */
export function writeTerms(path: string): string {
  const [route, query, hash] = split(path);
  const out = new URLSearchParams();
  for (const [key, value] of query) {
    if (key.startsWith(`f.${OWN}`)) out.append("attr", `${key.slice(OWN.length + 2)}:${value}`);
    else out.append(key, value);
  }
  return joined(route, out, hash);
}

/** `useListAddress` for a list with attribute filters of this kind. */
export function useTermAddress(currentPath: string, navigate: Navigate, old?: OldNames): [ListState, (state: ListState) => void, OpenRow] {
  const path = useMemo(() => readTerms(currentPath, old), [currentPath, old]);
  const [state, onState, open] = useListAddress(path, (to, opts) => navigate(writeTerms(to), opts));
  // `open.href` begins with the base of the portal, which holds no filter.
  return [state, onState, { ...open, href: (id) => writeTerms(open.href(id)) }];
}

/** The attribute filters as the server reads them. */
export const termsOf = (filters: Filters): string[] =>
  Object.entries(filters).filter(([k]) => isTerm(k)).flatMap(([k, values]) => values.map((v) => `${k.slice(OWN.length)}:${v}`));

/** The filters with these attribute filters in place of the ones they had. */
export const withTerms = (filters: Filters, terms: string[]): Filters => ({
  ...Object.fromEntries(Object.entries(filters).filter(([k]) => !isTerm(k))),
  ...Object.fromEntries(terms.map(parseTerm).map((t) => [OWN + t.attribute, [formatTerm({ ...t, attribute: "" }).slice(1)]])),
});

/** What the list is asked: its state without the attribute filters, which stand in the path. */
export function askTerms(path: string, state: ListState): { path: string; state: ListState } {
  const terms = termsOf(state.filters);
  if (terms.length === 0) return { path, state };
  const query = new URLSearchParams(terms.map((t) => ["attr", t]));
  return { path: `${path}${path.includes("?") ? "&" : "?"}${query}`, state: { ...state, filters: withTerms(state.filters, []) } };
}

/** The attribute filters in use, for the marks over the list. */
export const termFilters = (filters: Filters, groups: AttributeGroup[] = []): ListFilter[] =>
  termsOf(filters).map((t) => {
    const term = parseTerm(t);
    return { id: OWN + term.attribute, label: termText(term, groups), kind: "only", elsewhere: true, options: [] };
  });

export type { RowAttribute };

const typeText = (type: AttributeType, unit: string | undefined, values: string[]) => values.map((v) => sayValue({ type, unit: undefined }, unit ? v.replace(` ${unit}`, "") : v)).join(", ");

interface Columns<R> {
  /** They wait in "Columns and sort". */
  hidden?: boolean;
  /** Where a row has them, when that is not `attributes`. */
  of?: (row: R) => RowAttribute[] | undefined;
}

/** A column for each attribute that lists show. */
export const termColumns = <R extends object>(groups: AttributeGroup[] = [], kind: AttributeGroup["kinds"][number], { hidden = true, of = (row) => (row as { attributes?: RowAttribute[] }).attributes }: Columns<R> = {}): ListColumn<R>[] =>
  groups.filter((g) => g.kinds.includes(kind)).flatMap((g) => g.attributes.filter((a) => a.show_in_lists && !a.retired).map((a) => {
    const id = `attr.${attributeRef(g.key, a.key)}`;
    return {
      id,
      label: a.label,
      text: (row: R) => typeText(a.type, a.unit, of(row)?.find((x) => x.filter === id)?.values ?? []) || "None",
      width: 110,
      hidden,
    };
  }));

/** The href of a list with filters, for a link into it. */
export const listHref = (path: string) => inBase(writeTerms(path));

/** For a list whose attribute conditions stand beside its other filters: that they narrow it, and how to take them off. */
export const byAttributes = (terms: string[], onChange: (terms: string[]) => void) => (terms.length > 0 ? { name: "attributes", onClear: () => onChange([]) } : undefined);
