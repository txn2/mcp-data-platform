import type { ViewQuestion, ViewRow } from "@/api/portal/hooks/viewList";
import type { ViewLayout } from "@/api/portal/hooks/views";
import type { AttributeGroup } from "@/api/portal/hooks/attributes";
import { termFilters } from "@/components/attributes/termList";
import { fileKindName } from "@/lib/fileKindName";
import { readDays, sayDays } from "@/lib/list";
import { firstOf } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { KIND_WORD, kindWord, STATUS } from "../parts/words";

// What a view shows, in words: its filters, its layout and who has it.

export const LAYOUTS: { value: ViewLayout; label: string }[] = [
  { value: "table", label: "Rows" },
  { value: "grid", label: "Pictures" },
  { value: "board_status", label: "Board by status" },
  { value: "board_tag", label: "Board by tag" },
];
export const layoutWord = (layout: ViewLayout) => LAYOUTS.find((l) => l.value === layout)?.label ?? "Rows";

/** Words that a view looks for are kept beside its filters, so that they can be taken off like one. */
export const CONTAINS = "contains";

const PERIOD: Record<string, string> = { "1h": "in the last hour", "24h": "in the last 24 hours", "7d": "in the last 7 days", "30d": "in the last 30 days", "90d": "in the last 90 days" };
const inTime = (value: string) => {
  if (PERIOD[value]) return PERIOD[value];
  return readDays(value) ? sayDays(value).replace(/^./, (c) => c.toLowerCase()) : value;
};

export interface ViewNames {
  nameOf: (email: string) => string;
  /** Collections and projects, by id. */
  names?: Record<string, string>;
  groups?: AttributeGroup[];
}

/** "a or b", "a, b or 4 more" */
function either(values: string[]): string {
  const said = values.length > 3 ? [...values.slice(0, 2), `${values.length - 2} more`] : values;
  return said.length < 2 ? said.join("") : `${said.slice(0, -1).join(", ")} or ${said[said.length - 1]}`;
}
type Says = (values: string[], names: ViewNames) => string;
const UNOPENED: Record<string, string> = { "30d": "Not opened for 30 days", "90d": "Not opened for 90 days", "180d": "Not opened for 180 days", never: "Never opened" };
const known = (id: string, names: Record<string, string> = {}, none = "one you cannot open") => names[id] ?? none;

const SAYS: Record<string, Says> = {
  [CONTAINS]: (v) => `Contains “${v[0]}”`,
  scope: ([v]) => (v === "mine" ? "Owned by you" : "Shared with you"),
  every_tag: (v) => (v.length === 1 ? `Tag: ${v[0]}` : `Tags: ${firstOf(v, 5)}`),
  tag: (v) => `Tag: ${either(v)}`,
  owner: (v, { nameOf }) => `Owner: ${either(v.map(nameOf))}`,
  kind: (v) => either(v.map((k) => KIND_WORD[k] ?? k)),
  content_type: (v) => either(v.map((t) => kindWord(fileKindName({ contentType: t })))),
  status: (v) => either(v.map((s) => STATUS[s as keyof typeof STATUS]?.word ?? s)),
  verified: () => "Verified",
  starred: () => "Starred",
  incomplete: () => "Not complete",
  collection: (v, { names }) => (v.some((id) => names?.[id]) ? `In ${either(v.filter((id) => names?.[id]).map((id) => known(id, names)))}` : "In a collection you cannot open"),
  project: (v, { names }) => `Project: ${either(v.map((id) => (id === "none" ? "none" : known(id.replace("only:", ""), names))))}`,
  created: ([v = ""]) => `Created ${inTime(v)}`,
  updated: ([v = ""]) => `Updated ${inTime(v)}`,
  connection: (v) => `Made from ${either(v)}`,
  source: (v) => `Uses ${either(v.map((s) => s.split("/").pop() ?? s))}`,
  unopened: ([v = ""]) => UNOPENED[v] ?? "Not opened lately",
};

export interface SaidFilter {
  id: string;
  text: string;
}

/** Each filter of a view in words. */
export function saysFilters(filters: Record<string, string[]>, names: ViewNames): SaidFilter[] {
  const plain = Object.keys(SAYS).filter((id) => filters[id]?.length).map((id) => ({ id, text: SAYS[id]!(filters[id]!, names) }));
  return [...plain, ...termFilters(filters, names.groups).map(({ id, label }) => ({ id, text: label }))];
}

/** The filters of a view with the words it looks for among them. */
export const allFilters = ({ q = "", filters }: Pick<ViewQuestion, "q" | "filters">) => (q ? { [CONTAINS]: [q], ...filters } : filters);

/** Who can open a view, in one line. */
export function whoHas({ mine, shared_with: s, permission }: Pick<ViewRow, "mine" | "shared_with" | "permission">): string {
  if (!mine) return permission === "editor" ? "You can edit" : "You can view";
  if (!s) return "Only you";
  if (s.everyone) return "Everyone signed in";
  return [s.people && plural(s.people, "person", "people"), s.personas && plural(s.personas, "persona")].filter(Boolean).join(" and ") || "Only you";
}
