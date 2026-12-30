import { describe, expect, it } from "vitest";

import type { CatalogGroup } from "@/api/admin/hooks/attributeGroups";
import { draftsOf, newOption, noneOffered, optionProblems, optionsInput, sayLosses } from "./optionDrafts";
import { found, held, moved, sayDelete, sayOptions, sayWhere } from "./words";

const saved = [
  { key: "build", label: "Build", aliases: ["Construction"], uses: 9 },
  { key: "building", label: "Building", aliases: [], uses: 2 },
  { key: "run", label: "Run", aliases: [], uses: 4 },
];

const group = (part: Partial<CatalogGroup> = {}): CatalogGroup => ({
  id: "g1", key: "client", label: "Client project", description: "Who pays", visibility: "readers", kinds: ["project", "site"], on_every_project: true,
  attributes: [
    { id: "a1", key: "code", label: "Billing code", type: "text", visibility: "readers", uses: 23 },
    { id: "a2", key: "phase", label: "Phase", type: "choice", visibility: "readers", uses: 0, options: saved },
  ],
  uses: { project: 23 },
  ...part,
});

describe("the options of a choice", () => {
  it("cannot share a spelling, however it is written", () => {
    const options = [...draftsOf(saved), { ...newOption(), id: "x", label: "con-struction" }];
    expect(optionProblems(options)).toEqual({ x: "“con-struction” is used by two options. Remove it from one of them." });
  });

  it("need a name, and one that was not typed in at all is left out", () => {
    expect(optionProblems([newOption()])).toEqual({});
    expect(optionProblems([{ ...newOption(), id: "x", also: "North" }])).toEqual({ x: "Enter a name with at least one letter or number." });
    expect(optionsInput([newOption()]).options).toEqual([]);
    expect(noneOffered([newOption()])).toBe(true);
  });

  it("are merged and saved together, and say what that does", () => {
    const options = draftsOf(saved).map((o) => (o.key === "building" ? { ...o, into: "build" } : o.key === "run" ? { ...o, retired: true } : o));
    expect(optionsInput(options).merge).toEqual([{ from: "building", into: "build" }]);
    expect(optionsInput(options).options).toHaveLength(3);
    expect(sayLosses(options, saved, (n) => held(n, ["project"]))).toEqual([
      "“Building” becomes “Build” on 2 projects. This cannot be undone.",
      "4 projects keep “Run”. It can no longer be chosen.",
    ]);
  });
});

describe("a group", () => {
  it("says where it is", () => {
    expect(sayWhere(group())).toBe("Every project, and sites that add it");
    expect(sayWhere(group({ on_every_project: false, kinds: ["asset", "resource_folder"] }))).toBe("Can be added to assets and resource folders");
    expect(sayWhere(group({ on_every_project: false, kinds: ["epic", "work_item"] }))).toBe("Epics and work items of projects that turn it on");
    expect(sayWhere(group({ kinds: ["project", "site", "epic", "work_item"], on_every_epic: true }))).toBe("Every project and epic, sites that add it, and work items of projects that turn it on");
    expect(sayWhere(group({ on_every_project: false, kinds: ["work_item"], on_every_work_item: true }))).toBe("Every work item");
  });

  it("is found by its attributes, their options and other spellings", () => {
    expect(found(group(), "construction")?.map((a) => a.key)).toEqual(["phase"]);
    expect(found(group(), "client")).toHaveLength(2);
    expect(found(group(), "zebra")).toBeNull();
  });

  it("says why it cannot be deleted, before anything is sent", () => {
    expect(sayDelete(group())).toMatchObject({ can: false, title: "Client project is in use" });
    expect(sayDelete(group({ attributes: [], uses: { site: 4 } })).text).toBe("It was added to 4 items, although it has no values. Remove it there first.");
    expect(sayDelete(group({ attributes: [], uses: {} }))).toEqual({ can: true, title: "Delete Client project?", text: "It has no attributes. This cannot be undone." });
  });

  it("puts one at another place", () => {
    expect(moved(["a", "b", "c"], "a", 2)).toEqual(["b", "c", "a"]);
    expect(moved(["a", "b", "c"], "c", 0)).toEqual(["c", "a", "b"]);
  });

  it("does not list options without an end", () => {
    expect(sayOptions({ options: Array.from({ length: 9 }, (_, i) => ({ key: `${i}`, label: `R${i}`, aliases: [], retired: i === 8 })) })).toBe("R0, R1, R2, R3, R4, R5 and 2 more. 1 retired");
  });
});
