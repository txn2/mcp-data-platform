import { describe, expect, it } from "vitest";
import type { CatalogKnowledge, KnowledgeChange } from "@/api/admin/hooks";
import { changeBy, changeSummary, itemChangeLabel, olderLoaders, trustState, when } from "./knowledgeText";

const change = (over: Partial<KnowledgeChange>): KnowledgeChange => ({
  id: "c", catalog: "c", status: "applied", trigger: "schedule", created_by: "", created_at: new Date().toISOString(),
  report: { pages: [], automations: [], held: [], skipped: [] }, ...over,
});

describe("knowledge text", () => {
  it("summarizes an update", () => {
    expect(changeSummary(change({}))).toBe("Applied: nothing changed");
    expect(changeSummary(change({ status: "discarded", report: { pages: [{ name: "a", change: "added" }], automations: [{ name: "lib", kind: "library", change: "changed", version: 3, from: 2 }], held: [], skipped: [] } })))
      .toBe("Discarded: a added, lib library version 3");
    const many = Array.from({ length: 6 }, (_, i) => ({ name: `p${i}`, change: "changed" as const }));
    expect(changeSummary(change({ status: "pending", report: { pages: many, automations: [], held: [], skipped: [] } }))).toMatch(/^Waiting: .*and 2 more$/);
    expect(changeBy(change({}))).toBe("Scheduled check");
    expect(changeBy(change({ trigger: "manual" }))).toBe("Check now");
  });

  it("labels each item change", () => {
    expect(itemChangeLabel({ name: "a", change: "added" })).toBe("Added");
    expect(itemChangeLabel({ name: "a", change: "changed" })).toBe("Changed");
    expect(itemChangeLabel({ name: "a", change: "changed", version: 2, from: 1 })).toBe("Version 2 from version 1");
  });

  it("counts loaders of older library versions", () => {
    expect(olderLoaders({ name: "l", kind: "library", version: 3, status: "serving", loaders: { "3": 4, "1": 1 } }))
      .toEqual(["1 automation loads version 1"]);
  });

  it("tells a catalog never trusted from one whose trust was removed", () => {
    const k = { trusted: false, pages: [], automations: [], history: [] } as unknown as CatalogKnowledge;
    expect(trustState(k)).toBe("never");
    expect(trustState({ ...k, history: [change({})] })).toBe("removed");
    expect(trustState({ ...k, trusted: true })).toBe("trusted");
    expect(when(undefined)).toBe("");
    expect(when(new Date().toISOString())).toMatch(/^today at/);
  });
});
