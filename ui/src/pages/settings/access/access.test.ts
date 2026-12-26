import { describe, expect, it } from "vitest";

import type { AccessChange } from "@/api/admin/hooks/personaRule";
import { draftPlan, limitTrouble } from "./draftPlan";
import { peopleFound, rulePlan, sayAffected, sayHeld } from "./personaRule";

const held = (name: string, external = false) => ({ name, display_name: name, priority: 1, external });
const change = (now: string[], then: string[], outside = "") => ({ email: "ann@example.com", name: "Ann Lee", now: now.map((n) => held(n, n === outside)), then: then.map((n) => held(n, n === outside)) }) as unknown as AccessChange;

describe("which personas count", () => {
  it("says what somebody has now and then", () => {
    expect(sayHeld(change(["Engineer"], ["Engineer", "Analyst"]))).toBe("Now only Engineer. After the change, also Analyst");
    expect(sayHeld(change(["Engineer", "Analyst"], ["Engineer"]))).toBe("Now Engineer, Analyst. After the change, only Engineer");
    expect(sayHeld(change(["Engineer"], ["Guest"], "Guest"))).toContain("which is for people outside your company");
  });

  it("asks with the number of people, also where they could not be counted", () => {
    const ask = (affected: Parameters<typeof rulePlan>[0]) => rulePlan(affected).risks!({ combine: "priority" }, { combine: "all" }, undefined);
    const preview = { changes: [change([], [])], more: 4, less: 1 } as unknown as NonNullable<Parameters<typeof rulePlan>[0]["preview"]>;
    expect(ask({ preview, failed: false })[0]?.text).toContain("4 people gain access, 1 lose access, immediately.");
    expect(ask({ failed: true })[0]?.text).toBe("The affected people could not be determined.");
    expect(ask({ failed: false })[0]?.text).toContain("still being counted");
    expect(ask({ preview: { ...preview, changes: [] }, failed: false })).toEqual([]);
    expect(sayAffected({ more: 0, less: 0 })).toBe("No access changes");
  });

  it("finds people by name, address and persona", () => {
    const all = [change(["Engineer"], ["Analyst"])];
    expect(peopleFound(all, "lee")).toHaveLength(1);
    expect(peopleFound(all, "analyst")).toHaveLength(1);
    expect(peopleFound(all, "manager")).toHaveLength(0);
  });
});

describe("how long automations can be tested", () => {
  it("says which limit does not work any more", () => {
    const settings = { max_seconds: 900, unknown_personas: ["old"] };
    expect(limitTrouble({ persona: "old", seconds: 60 }, settings, undefined)).toContain("no longer exists");
    expect(limitTrouble({ persona: "a", seconds: 60 }, settings, ["b"])).toContain("no longer exists");
    expect(limitTrouble({ persona: "a", seconds: 1800 }, settings, ["a"])).toBe("Limited to 15 minutes, the highest possible value");
    expect(limitTrouble({ persona: "a", seconds: 900 }, settings, ["a"])).toBe("");
  });

  it("names each persona with its time", () => {
    const [field] = draftPlan((p) => p.toUpperCase()).fields;
    expect(field!.say!([{ persona: "a", seconds: 300 }] as never, { personas: [] })).toContain("A 5 minutes");
  });
});
