import type {
  CatalogKnowledge,
  KnowledgeAutomationView,
  KnowledgeChange,
  KnowledgeChangeItem,
} from "@/api/admin/hooks";

// The words the catalog's Knowledge section says about what an import did
// (#2880), kept apart from the section so each sentence is tested alone.

/** CHECK_INTERVALS are the schedules offered, in seconds; 0 checks on request only. */
export const CHECK_INTERVALS = [
  { label: "Daily", value: 86400 },
  { label: "Weekly", value: 604800 },
  { label: "Monthly", value: 2592000 },
  { label: "Only when I check", value: 0 },
] as const;

export function when(stamp?: string): string {
  if (!stamp) return "";
  const d = new Date(stamp);
  const today = new Date();
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (d.toDateString() === today.toDateString()) return `today at ${time}`;
  return d.toLocaleDateString([], { month: "short", day: "numeric" });
}

/** libraryName is how a vendor library is named where it is loaded. */
export function libraryName(catalog: string, name: string): string {
  return `lib:${catalog}/${name}`;
}

/** automationName is a template by its name and a library by its load name. */
export function automationName(catalog: string, a: { name: string; kind: string }): string {
  return a.kind === "library" ? libraryName(catalog, a.name) : a.name;
}

/** olderLoaders says how many automations still load an older version of a library. */
export function olderLoaders(a: KnowledgeAutomationView): string[] {
  return Object.entries(a.loaders ?? {})
    .filter(([v]) => Number(v) !== a.version)
    .sort(([x], [y]) => Number(x) - Number(y))
    .map(([v, n]) => `${n} automation${n === 1 ? "" : "s"} load${n === 1 ? "s" : ""} version ${v}`);
}

function itemPhrase(i: KnowledgeChangeItem, library: boolean): string {
  if (library && i.change !== "removed") {
    return `${i.name} library version ${i.version ?? ""}`.trim();
  }
  return `${i.name} ${i.change}`;
}

/** changeSummary is one history line: what an update did to pages and automations. */
export function changeSummary(c: KnowledgeChange): string {
  const r = c.report;
  const verb = c.status === "pending" ? "Waiting" : c.status === "discarded" ? "Discarded" : "Applied";
  if (r.first) {
    const pages = r.pages.length;
    const autos = r.automations.length;
    return `First import: ${pages} page${pages === 1 ? "" : "s"}, ${autos} automation${autos === 1 ? "" : "s"}`;
  }
  const parts = [
    ...r.pages.map((p) => itemPhrase(p, false)),
    ...r.automations.map((a) => itemPhrase(a, a.kind === "library")),
  ];
  if (parts.length === 0) return `${verb}: nothing changed`;
  const shown = parts.slice(0, 4).join(", ");
  return `${verb}: ${shown}${parts.length > 4 ? `, and ${parts.length - 4} more` : ""}`;
}

/** changeBy is who or what started an update. */
export function changeBy(c: KnowledgeChange): string {
  if (c.trigger === "schedule") return "Scheduled check";
  return c.created_by ? `${c.created_by}, Check now` : "Check now";
}

/** itemChangeLabel says what a held update does to one item. */
export function itemChangeLabel(i: KnowledgeChangeItem): string {
  if (i.change === "removed") return "Removed: leaves search and fetch, its history is kept";
  if (i.change === "added") return "Added";
  if (i.from) return `Version ${i.version} from version ${i.from}`;
  return "Changed";
}

/** trustState is which of the section's no-import states the catalog is in. */
export function trustState(k: CatalogKnowledge): "trusted" | "never" | "removed" {
  if (k.trusted) return "trusted";
  const imported = k.pages.length > 0 || k.automations.length > 0 || k.history.some((h) => h.status === "applied");
  return imported ? "removed" : "never";
}
