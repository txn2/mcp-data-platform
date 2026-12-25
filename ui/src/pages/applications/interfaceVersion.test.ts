import { expect, it } from "vitest";

import { fits, sayRange } from "./interfaceVersion";

it.each([
  [">=2 <4", 3, true], [">=2 <4", 4, false], [">=2 <4", 1, false], ["=3", 3, true], ["3", 4, false], [">2", 2, false], ["<=5", 5, true], ["", 9, true], [undefined, 9, true], [">=2 <4", 0, true], ["two", 2, false],
])("%s with version %d", (range, version, works) => expect(fits(range, version)).toBe(works));

it.each([[">=2 <4", "2 to 3"], [">=2 <3", "2"], ["=3", "3"], [">=2", "2 or later"], ["<4", "3 or earlier"], [">4 <2", ">4 <2"], ["two", "two"]])("says %s as %s", (range, said) => expect(sayRange(range)).toBe(said));
