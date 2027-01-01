import { describe, expect, it } from "vitest";

import type { WorkChange } from "@/api/portal/hooks/work";
import type { SentencePart } from "@/lib/discussion";
import { changesOf, datesOf } from "./story";

// What the history of a work item or an epic says of its dates (#3591).

const sayDid = (parts: SentencePart[]) => parts.map((p) => p.text).join("");
const YEAR = new Date().getFullYear();
const [FIRST, LAST] = [`${YEAR}-01-04`, `${YEAR}-01-15`];
const told = { id: "kp_1", epic: false, epics: [], whoIs: () => ({ name: "Priya Patel" }) };
const entry = (action: string, from: string, to: string) => changesOf([{ action, from, to, actor: "priya@example.com", agent: false, at: "2026-12-20T10:00:00Z" } as WorkChange], told)[0]!;

describe("a change of both dates", () => {
  it.each([
    ["", `${FIRST}/${LAST}`, "set the start date to Jan 4 and the due date to Jan 15", "", "start Jan 4, due Jan 15"],
    [`/${LAST}`, `${FIRST}/`, "set the start date to Jan 4 and removed the due date", "due Jan 15", "start Jan 4"],
    [`${FIRST}/`, `/${LAST}`, "set the due date to Jan 15 and removed the start date", "start Jan 4", "due Jan 15"],
    [`${FIRST}/${LAST}`, "", "removed the start date and the due date", "start Jan 4, due Jan 15", ""],
  ])("from %s to %s is one entry with both before and after", (from, to, did, before, after) => {
    for (const action of ["work_dates", "epic_dates"]) {
      const said = entry(action, from, to);
      expect(sayDid(said.did)).toBe(did);
      expect([said.what, said.before, said.after]).toEqual(["dates", before, after]);
    }
  });

  it("is put back as the two it had", () => {
    expect(datesOf(`${FIRST}/`)).toEqual({ start: FIRST, due: "" });
    expect(datesOf("")).toEqual({ start: "", due: "" });
  });
});

it("says a start date that was set or removed", () => {
  expect(sayDid(entry("work_start", "", FIRST).did)).toBe("set the start date to Jan 4");
  expect(sayDid(entry("epic_start", FIRST, "").did)).toBe("removed the start date");
});
