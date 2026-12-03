import type { SavedView, ViewFilters, ViewLayout, ViewShare } from "@/api/portal/hooks/views";

// The words a view's definition is shown in (#2505): its layout, its sort, its
// filters as chips, and who it is shared with. Kept apart from the pages so
// the list, the view and the form name a filter the same way.

export const LAYOUTS: { value: ViewLayout; label: string }[] = [
  { value: "grid", label: "Grid" },
  { value: "table", label: "Table" },
  { value: "board_status", label: "Board by status" },
  { value: "board_tag", label: "Board by tag" },
];

export const SORTS: { value: string; label: string }[] = [
  { value: "updated_at:desc", label: "Updated, newest first" },
  { value: "updated_at:asc", label: "Updated, oldest first" },
  { value: "created_at:desc", label: "Created, newest first" },
  { value: "created_at:asc", label: "Created, oldest first" },
  { value: "name:asc", label: "Name" },
  { value: "size_bytes:desc", label: "Size, largest first" },
];

export const STATUS_LABELS: Record<string, string> = {
  draft: "Draft",
  published: "Published",
  deprecated: "Deprecated",
  none: "No status",
};

const SCOPE_LABELS: Record<string, string> = {
  all: "Everything I can open",
  mine: "Mine",
  shared: "Shared with me",
};

export function layoutLabel(layout: ViewLayout): string {
  return LAYOUTS.find((l) => l.value === layout)?.label ?? "Grid";
}

export function sortLabel(sort: string): string {
  return SORTS.find((s) => s.value === sort)?.label ?? sort;
}

function day(iso?: string): string {
  return iso ? iso.slice(0, 10) : "";
}

function rangeText(from?: string, to?: string): string {
  if (from && to) return `${day(from)} to ${day(to)}`;
  if (from) return `since ${day(from)}`;
  return `before ${day(to)}`;
}

const one = (cond: unknown, text: string): string[] => (cond ? [text] : []);

/** Each filter's chips, in the order the header shows them. */
const CHIP_MAKERS: ((f: ViewFilters) => string[])[] = [
  (f) => one(f.scope && f.scope !== "all", SCOPE_LABELS[f.scope ?? ""] ?? String(f.scope)),
  (f) => one(f.q, `Text: ${f.q}`),
  (f) => (f.tags ?? []).map((t) => `Tag: ${t}`),
  (f) => one(f.authors?.length, `Authors: ${(f.authors ?? []).join(", ")}`),
  (f) => one(f.status, `Status: ${STATUS_LABELS[f.status ?? ""] ?? f.status}`),
  (f) => one(f.verified, "Verified only"),
  (f) => one(f.content_types?.length, `Type: ${(f.content_types ?? []).join(", ")}`),
  (f) => one(f.created_from || f.created_to, `Created: ${rangeText(f.created_from, f.created_to)}`),
  (f) => one(f.updated_from || f.updated_to, `Updated: ${rangeText(f.updated_from, f.updated_to)}`),
  (f) =>
    one(f.source_connection || f.source_target, `Source: ${[f.source_connection, f.source_target].filter(Boolean).join(" · ")}`),
];

/** A view's filters as the chips its header shows, in a fixed order. */
export function filterChips(f: ViewFilters): string[] {
  return CHIP_MAKERS.flatMap((make) => make(f));
}

/** One line summing a view's filters, for the Views list. */
export function filterSummary(f: ViewFilters): string {
  const chips = filterChips(f);
  return chips.length === 0 ? "No filters: every asset you can open" : chips.join("; ");
}

/** Who one share reaches, as the share list names it. */
export function audienceOf(s: ViewShare): string {
  if (s.everyone) return "Everyone signed in";
  if (s.shared_with_persona) return `${s.shared_with_persona} persona`;
  return s.shared_with_email || s.shared_with_user_id || "Someone";
}

export function permissionWord(p: string): string {
  return p === "editor" ? "can edit" : "can view";
}

/** Who a view is shared with, in a few words: "Only you", a persona, or a count. */
export function sharedWithText(shares: ViewShare[]): string {
  if (shares.length === 0) return "Only you";
  if (shares.length === 1) return `${audienceOf(shares[0]!)} · ${permissionWord(shares[0]!.permission)}`;
  const anyEditor = shares.some((s) => s.permission === "editor");
  return `${shares.length} audiences · ${anyEditor ? "some can edit" : "can view"}`;
}

/** What the caller may do with a view, for the Shared with me list. */
export function youCan(v: SavedView): string {
  return v.permission === "viewer" ? "View" : "Edit filters";
}

/** Whether the filters narrow anything at all. */
export function hasFilters(f: ViewFilters): boolean {
  return filterChips(f).length > 0 || !!f.collection_id;
}

/** The filters with every empty value removed, as a save sends them. */
export function cleanFilters(f: ViewFilters): ViewFilters {
  const out: ViewFilters = {};
  for (const [k, v] of Object.entries(f) as [keyof ViewFilters, unknown][]) {
    if (v === undefined || v === "" || v === false) continue;
    if (Array.isArray(v) && v.length === 0) continue;
    (out as Record<string, unknown>)[k] = v;
  }
  if (out.scope === "all") delete out.scope;
  return out;
}

export function shortDate(iso: string): string {
  const d = new Date(iso);
  const today = new Date();
  if (d.toDateString() === today.toDateString()) return "Today";
  return d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
}
