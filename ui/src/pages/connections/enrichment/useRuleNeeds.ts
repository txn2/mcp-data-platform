import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useRules } from "@/api/admin/hooks/enrichmentRules";
import type { Need } from "@/components/ui/detail-parts";
import { pageOf } from "../words";
import { nameOf } from "./draft";
import { sayOff } from "./words";

/** The rules that the portal turned off, said on every part of the page but their own list. */
export function useRuleNeeds(c: ListedConnection, part: string | undefined, go: (path: string) => void): Need[] {
  const rules = useRules(c.name, c.kind === "mcp").data ?? [];
  if (part === "enrichment") return [];
  return rules.filter((r) => r.off_reason).map((r) => ({
    id: r.id, title: `The rule “${nameOf(r)}” was turned off automatically`, text: sayOff(r.off_reason!),
    act: "Edit rule", onAct: () => go(`${pageOf(c, "enrichment")}?${new URLSearchParams({ rule: r.id })}`),
  }));
}
