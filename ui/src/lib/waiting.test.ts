import { expect, it } from "vitest";

import type { WaitsOn } from "@/api/portal/hooks/waiting";
import { queueTitle, sayWaitsOn, sayWhyOn } from "./waiting";

const nameOf = (email: string) => ({ "lee@example.com": "Lee Park", "kim@example.com": "Kim Cho" })[email] ?? email;
const on = (over: Partial<WaitsOn>): WaitsOn => ({ people: [], why: "named", ...over });

it("names who a request waits on, the reader first, and why", () => {
  const me = "Sam@example.com";
  expect(sayWaitsOn(on({ people: ["sam@example.com"] }), me, nameOf)).toBe("you");
  expect(sayWaitsOn(on({ people: ["lee@example.com", "sam@example.com", "kim@example.com"] }), me, nameOf)).toBe("you, Lee Park and Kim Cho");
  expect(sayWaitsOn(on({ why: "queue", queue: "administrators" }), me, nameOf)).toBe("Administrators");
  expect(sayWaitsOn(on({ why: "queue", queue: "finance, administrators" }), me, nameOf)).toBe("finance or Administrators");
  expect(sayWhyOn(on({ why: "asked", people: ["sam@example.com"] }), me)).toBe("You asked for this.");
  expect(sayWhyOn(on({ why: "asked", people: ["lee@example.com"] }), me)).toBe("They asked for this.");
  expect(sayWhyOn(on({ why: "owner", owned: "site", people: ["sam@example.com"] }), me)).toBe("You own this site.");
  expect(sayWhyOn(on({ people: ["lee@example.com"] }), me)).toBe("Named as approver.");
  expect(sayWhyOn(on({ why: "queue", queue: "administrators" }), me)).toBe("");
  expect(queueTitle("administrators")).toBe("Administrator requests");
});
