import { expect, it } from "vitest";

import { afterTitle, headingsOf, withoutTitle } from "./headings";

it.each([
  ["# Returns\n\nWe take it back.", "We take it back."],
  ["\n## **returns** ##\nWe take it back.", "We take it back."],
  ["Returns\n=======\n\nWe take it back.", "We take it back."],
  ["# Returns", ""],
])("leaves out a title that is repeated: %j", (text, rest) => {
  expect(withoutTitle(text, "Returns").trim()).toBe(rest);
});

it.each([
  "# Returns without a receipt\n\nWe take it back.",
  "Returns are common.\n\n# Returns",
  "```\n# Returns\n```",
  "Returns\n\n- one",
  "    # Returns",
  "",
])("leaves every other text as it is: %j", (text) => {
  expect(withoutTitle(text, "Returns")).toBe(text);
});

it("counts the headings of the text that is shown", () => {
  expect(headingsOf(withoutTitle("# Returns\n\n## When\n\n## Who", "Returns"))).toEqual(["When", "Who"]);
});

it("leaves the title out of a passage that begins with it", () => {
  expect(afterTitle("Returns We take it back.", "Returns")).toBe("We take it back.");
  expect(afterTitle("Returns are common.", "Return")).toBe("Returns are common.");
});
