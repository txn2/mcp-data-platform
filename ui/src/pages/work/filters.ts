import type { FilterValue } from "@/api/list";
import { useWorkSummary, type WorkSummaryRow } from "@/api/portal/hooks/work";
import type { FilterChoice } from "@/components/ui/list-filters";
import { useMe } from "../projects/work/usePeople";
import type { WorkLook, WorkPart } from "./address";
import { NOBODY } from "./groups";

// What the list and the summary can be narrowed to beside the search, the
// status and the due date. Each is one entry of FILTERS: its button, its
// choices and what is said of it in use follow from that.

export interface Choices {
  options: FilterChoice[];
  load?: "loading" | "failed";
  onAgain: () => void;
}

/** The values of each filter with how many items each would leave, as the list answers them. */
export type Facets = Record<string, FilterValue[]>;

export interface WorkFilter {
  id: string;
  label: string;
  /** Several of them, in a sentence: "people". */
  many: string;
  parts: WorkPart[];
  /** Read when its panel opens, and to name what is chosen. */
  useChoices: (look: WorkLook, facets: Facets | undefined, on: boolean) => Choices;
  /** What a press on a choice changes, where that is more than the choice itself. */
  spread?: (was: string[], now: string[], options: FilterChoice[]) => string[];
}

/** The most values of a filter the server counts. */
const COUNTED = 200;

/** How many items a value would leave. Undefined where the server did not count it. */
function countOf(facet: FilterValue[] | undefined, value: string): number | undefined {
  const found = facet?.find((f) => f.value === value)?.count;
  return found ?? (facet && facet.length < COUNTED ? 0 : undefined);
}

/** Everyone or every project that has work: of the reader alone on My work. */
function useSummaryChoices(by: "person" | "project", { part }: WorkLook, on: boolean, toOptions: (rows: WorkSummaryRow[]) => FilterChoice[]): Choices {
  const read = useWorkSummary(by, part === "my-work" ? "f.person=me" : "", on);
  return { options: toOptions(read.data?.rows ?? []), load: read.data ? undefined : read.isError ? "failed" : "loading", onAgain: () => void read.refetch() };
}

function usePeopleChoices(look: WorkLook, facets: Facets | undefined, on: boolean): Choices {
  const me = useMe();
  return useSummaryChoices("person", look, on, (rows) => {
    const isMe = (r: WorkSummaryRow) => r.key.toLowerCase() === me;
    const nameOf = (r: WorkSummaryRow) => (r.key === "" ? NOBODY : `${r.name || r.key}${isMe(r) ? " (you)" : ""}`);
    return [...rows].sort((a, b) => Number(isMe(b)) - Number(isMe(a))).map((r) => ({ value: r.key, label: nameOf(r), count: countOf(facets?.person, r.key) }));
  });
}

/** The projects, each with the ones below it after it, as the server orders them. */
function useProjectChoices(look: WorkLook, facets: Facets | undefined, on: boolean): Choices {
  return useSummaryChoices("project", look, on, (rows) => {
    const deep = new Map<string, number>();
    return rows.map((r) => {
      const depth = r.parent !== undefined && deep.has(r.parent) ? deep.get(r.parent)! + 1 : 0;
      deep.set(r.key, depth);
      return { value: r.key, label: r.name || r.key, depth, count: countOf(facets?.project, r.key) };
    });
  });
}

/** The epics of the items that match everything else. */
function useEpicChoices(_look: WorkLook, facets: Facets | undefined): Choices {
  return { options: (facets?.epic ?? []).map(({ value, label, count }) => ({ value, label: label || value, count })), load: facets ? undefined : "loading", onAgain: () => undefined };
}

/** A project is chosen, and given up, with the ones below it. Each of those can be given up by itself. */
export function withBelow(was: string[], now: string[], options: FilterChoice[]): string[] {
  const on = now.find((v) => !was.includes(v));
  const flipped = on ?? was.find((v) => !now.includes(v));
  const at = options.findIndex((o) => o.value === flipped);
  if (at < 0) return now;
  const depth = options[at]!.depth ?? 0;
  const end = options.findIndex((o, i) => i > at && (o.depth ?? 0) <= depth);
  const below = options.slice(at + 1, end < 0 ? undefined : end).map((o) => o.value);
  return on === undefined ? now.filter((v) => !below.includes(v)) : [...new Set([...now, ...below])];
}

export const FILTERS: WorkFilter[] = [
  { id: "person", label: "Person", many: "people", parts: ["all-work"], useChoices: usePeopleChoices },
  { id: "project", label: "Project", many: "projects", parts: ["my-work", "summary", "all-work"], useChoices: useProjectChoices, spread: withBelow },
  { id: "epic", label: "Epic", many: "epics", parts: ["all-work"], useChoices: useEpicChoices },
];

export const filtersOf = (part: WorkPart) => FILTERS.filter((f) => f.parts.includes(part));

/** What a filter in use says: two by name, more by how many. */
export function sayFilterInUse({ many }: WorkFilter, chosen: string[], options: FilterChoice[]): string {
  if (chosen.length > 2) return `${chosen.length} ${many}`;
  return chosen.map((v) => options.find((o) => o.value === v)?.label ?? v).join(" or ");
}
