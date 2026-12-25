import type { CallsBy, CallShare, CallShares } from "@/api/admin/hooks/dashboard";
import { useNames } from "@/api/portal/hooks/names";
import type { BreakdownRow } from "@/components/ui/chart-breakdown";
import { formatUser } from "@/lib/formatUser";
import { plural } from "@/lib/values";

export const NO_CALLS = "Nothing was called in this time.";

/** The filter of the Events list that a row of each count leads to. */
export const FILTER_OF: Record<CallsBy, string> = { tool: "tool", reason: "cat", person: "by", persona: "persona", source: "src", kind: "kind" };

const OTHERS: Record<CallsBy, [one: string, many: string]> = {
  tool: ["other tool", "other tools"],
  reason: ["other reason", "other reasons"],
  person: ["other person", "other people"],
  persona: ["other persona", "other personas"],
  source: ["other source", "other sources"],
  kind: ["other kind", "other kinds"],
};

const NOTHING: Record<CallsBy, string> = { tool: "No tool", reason: "Not recorded", person: "Not known", persona: "No persona", source: "Not recorded", kind: "Not recorded" };

/** The rows of one count, the largest first, and what the listed ones leave out. */
export function useShares(by: CallsBy, { items, others, others_calls: calls, others_failed: failed }: CallShares, count: (s: CallShare) => number, note?: (s: CallShare) => string): BreakdownRow[] {
  const names = useNames(by === "person" ? items.map((s) => s.value).filter((v) => v.includes("@")) : []);
  const nameOf = ({ value, name }: CallShare) => {
    if (value === "") return NOTHING[by];
    if (by === "person") return names[value.toLowerCase()] ?? formatUser(value);
    return name || value;
  };
  const row = (s: CallShare): BreakdownRow => ({ key: s.value, name: nameOf(s), value: count(s), note: note?.(s) });
  const rows = items.map(row).filter((r) => r.value > 0).sort((a, b) => b.value - a.value);
  const rest = row({ value: "others", name: plural(others, ...OTHERS[by]), calls, failed });
  return rest.value > 0 ? [...rows, { ...rest, name: plural(others, ...OTHERS[by]), rest: true }] : rows;
}
