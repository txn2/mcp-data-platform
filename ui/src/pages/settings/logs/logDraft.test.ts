import { describe, expect, it } from "vitest";

import type { Log } from "@/api/portal/hooks/logs";
import { budgetChoices, draftOf, inputOf, lossesOf, nameProblem, newField, previewOf, whyNoBudget, type LogDraft } from "./logDraft";

const LOG: Log = {
  key: "visits", label: "Visits", description: "", on: ["work_item"], every_project: false, others: "members", position: 0, entries: 4, budget: { field: "distance", attribute: "plan.route", label: "Route" },
  fields: [
    { id: "1", key: "distance", label: "Distance", type: "number", visibility: "readers", unit: "km", required: true, uses: 4 },
    { id: "2", key: "kind", label: "Kind", type: "choice", visibility: "readers", uses: 3, options: [{ key: "a", label: "First", aliases: [], uses: 2 }, { key: "b", label: "Second", aliases: [], uses: 1 }] },
  ],
};
const CONNECTABLE = [{ attribute: "plan.route", label: "Route", group: "Plan", type: "whole_number" as const }, { attribute: "plan.cost", label: "Cost", group: "Plan", type: "money" as const }];
const with_ = (d: LogDraft, key: string, part: object): LogDraft => ({ ...d, fields: d.fields.map((f) => (f.key === key ? { ...f, ...part } : f)) });

describe("a logbook while it is set up", () => {
  it("is saved as it was read when nothing is changed", () => {
    const sent = inputOf(draftOf(LOG), CONNECTABLE);
    expect(sent).toMatchObject({ label: "Visits", on: ["work_item"], every_project: false, others: "members", budget: { field: "distance", attribute: "plan.route", label: "Route" } });
    expect(sent.fields.map((f) => [f.key, f.unit, f.required, f.options.map((o) => o.key)])).toEqual([["distance", "km", true, []], ["kind", "", false, ["a", "b"]]]);
  });

  it("compares a number with a number of either sort, and money with nothing here", () => {
    expect(budgetChoices(draftOf(LOG), CONNECTABLE).map((c) => c.label)).toEqual(["Distance compared with “Route” in Plan"]);
    const twice = [...CONNECTABLE, { ...CONNECTABLE[0]!, attribute: "contract.route", group: "Contract" }];
    expect(new Set(budgetChoices(draftOf(LOG), twice).map((c) => c.label)).size).toBe(2);
    expect(whyNoBudget(draftOf(), [])).toBe("Needs a field that adds up.");
    expect(whyNoBudget(draftOf(LOG), [])).toMatch(/^No attribute of projects, epics or work items has the same type/);
  });

  it("names a new field of a budget by its name, and drops a budget whose field is gone", () => {
    const f = { ...newField(), label: " Hours ", type: "duration" as const };
    const d: LogDraft = { ...draftOf(), fields: [f], budget: { field: f.id, attribute: "plan.time" } };
    expect(inputOf(d, []).budget).toMatchObject({ field: "Hours", attribute: "plan.time" });
    expect(inputOf({ ...d, fields: [newField()] }, []).budget).toBeNull();
    expect(inputOf(d, []).fields[0]).not.toHaveProperty("key");
  });

  it("needs a name for each field, and another one for each", () => {
    const d = draftOf(LOG);
    const [first, second] = d.fields;
    expect(nameProblem(d, { ...first!, label: " " })).toBe("Enter a name.");
    expect(nameProblem(d, { ...first!, label: "--" })).toBe("Enter a name with at least one letter or number.");
    expect(nameProblem(d, { ...first!, label: "kind " })).toBe("Another field has this name.");
    expect(nameProblem(with_(d, "kind", { retired: true }), { ...first!, label: "Kind" })).toBe("");
    expect(nameProblem(d, second!)).toBe("");
  });

  it("says what a save does to entries that are there", () => {
    const d = with_(with_(draftOf(LOG), "distance", { retired: true }), "kind", { options: draftOf(LOG).fields[1]!.options.map((o) => (o.key === "b" ? { ...o, into: "a" } : o)) });
    expect(lossesOf(d, LOG)).toEqual(["4 entries keep “Distance”. It can no longer be filled in.", "“Second” becomes “First” on 1 entry. This cannot be undone."]);
    expect(lossesOf(draftOf(LOG), LOG)).toEqual([]);
  });

  it("draws only the options that can be chosen", () => {
    const kind = draftOf(LOG).fields[1]!;
    expect(previewOf({ ...kind, options: [...kind.options, { ...kind.options[0]!, id: "x", label: " " }].map((o) => (o.key === "b" ? { ...o, retired: true } : o)) }).options?.map((o) => o.label)).toEqual(["First"]);
  });
});
