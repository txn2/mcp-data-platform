import { readdirSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

import { entries } from "./entries";

// Parts that were here before the gallery and have no entry yet. The list can
// only get shorter: a new file under components/ui needs an entry (#3267).
const NOT_YET = [
  "alert", "avatar", "badge", "card", "dialog", "input", "label", "select",
  "separator", "skeleton", "table", "tabs", "textarea",
];

const files = readdirSync(resolve(__dirname, "../components/ui"))
  .filter((f) => f.endsWith(".tsx") && !f.includes(".test."))
  .map((f) => f.replace(/\.tsx$/, ""));

describe("component gallery", () => {
  const covered = entries.flatMap((e) => e.covers);

  it("shows every shared component", () => {
    expect(files.filter((f) => !covered.includes(f) && !NOT_YET.includes(f))).toEqual([]);
  });

  it("names only files that exist, each in one place", () => {
    expect(covered.filter((f) => !files.includes(f))).toEqual([]);
    expect(new Set(covered).size).toBe(covered.length);
  });

  it("keeps the list of parts without an entry honest", () => {
    expect(NOT_YET.filter((f) => covered.includes(f) || !files.includes(f))).toEqual([]);
  });

  it("gives every entry an address of its own", () => {
    expect(new Set(entries.map((e) => e.id)).size).toBe(entries.length);
  });
});
