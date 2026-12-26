import { describe, expect, it } from "vitest";

import { differs, goOn, meet, type SectionField } from "./meet";

interface Form { days: number; name: string; list: string[] }

const FIELDS: SectionField<Form>[] = [{ id: "days", label: "Days" }, { id: "name", label: "Name" }, { id: "list", label: "List" }];
const was: Form = { days: 1, name: "a", list: ["x"] };

describe("what somebody else saved while the reader typed", () => {
  it("says which settings they changed, and whether they say what the reader has", () => {
    const theirs = { ...was, days: 2 };
    expect(meet(FIELDS, was, { ...was, name: "b" }, theirs)).toMatchObject({ agrees: false, changed: [{ id: "days" }] });
    expect(meet(FIELDS, was, { ...was, days: 2 }, theirs).agrees).toBe(true);
    expect(meet(FIELDS, was, { ...was, name: "b" }, { ...was, list: ["x"] })).toMatchObject({ agrees: true, changed: [] });
  });

  it("keeps what the reader typed over their values, or leaves out the ones they changed", () => {
    const mine = { ...was, days: 5, name: "b" };
    const theirs = { ...was, days: 2, list: ["x", "y"] };
    expect(goOn(FIELDS, was, mine, theirs)).toEqual({ days: 5, name: "b", list: ["x", "y"] });
    expect(goOn(FIELDS, was, mine, theirs, (f) => f.id !== "days")).toEqual({ days: 2, name: "b", list: ["x", "y"] });
  });

  it("compares lists by what is in them", () => {
    expect(differs(FIELDS, was, { ...was, list: ["x"] })).toBe(false);
    expect(differs(FIELDS, was, { ...was, list: [] })).toBe(true);
  });
});
