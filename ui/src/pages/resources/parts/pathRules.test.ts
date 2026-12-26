import { describe, it, expect } from "vitest";
import { folderName, pathProblem } from "./pathRules";

// The browser's copy of the folder-path rules. The server is the authority and
// checks every path again; what matters here is that the two agree on which
// paths are legal, and that a refusal names the rule rather than restating the
// whole grammar.

describe("paths the library accepts", () => {
  it.each([
    "data",
    "samples",
    "a",
    "data/media-manager",
    "data/media-manager/shows",
    "a/b/c/d/e/f/g/h",
    "a".repeat(31),
    "webhooks/orders/2026-09-26",
    "reports/2026/2026-q3",
    "9",
  ])("accepts %s", (path) => {
    expect(pathProblem(path)).toBeNull();
  });
});

describe("paths the library refuses", () => {
  it.each([
    ["", "required"],
    ["/data", "start or end"],
    ["data/", "start or end"],
    ["data//shows", "empty folder name"],
    ["data/../etc", "is not a valid folder name"],
    ["data/./shows", "is not a valid folder name"],
    ["a/b/c/d/e/f/g/h/i", "8 folders deep"],
    ["data/Shows", '"Shows" is not valid'],
    ["data/-2024", '"-2024" is not valid'],
    ["data/media_manager", '"media_manager" is not valid'],
    ["a".repeat(32), "is not valid"],
  ])("refuses %s and names the rule", (path, says) => {
    expect(pathProblem(path)).toContain(says);
  });

  it("names the depth rule for a path that breaks both bounds", () => {
    // Removing folders is what fixes it, so the character limit would send the
    // person shortening names that were never the problem.
    const tooDeepAndTooLong = Array(9).fill("a".repeat(31)).join("/");
    expect(pathProblem(tooDeepAndTooLong)).toContain("folders deep");
  });

  it("names the length rule for a legal-depth path that is still too long", () => {
    expect(pathProblem(Array(8).fill("a".repeat(31)).join("/"))).toContain("200 characters");
  });
});

describe("folderName (#3544)", () => {
  it.each([
    ["new-folder", "new-folder"],
    ["2026-09-26", "2026-09-26"],
    ["Spring Photos 2027", "spring-photos-2027"],
    ["Spring Photos (Final)", "spring-photos-final"],
    ["Café  menus / été", "cafe-menus-ete"],
    ["Sam's files", "sams-files"],
    ["  archive ", "archive"],
    ["A very long folder name that keeps going", "a-very-long-folder-name-that-ke"],
    ["Thirty one characters go here ab cd", "thirty-one-characters-go-here-a"],
    ["!!!", ""],
    ["", ""],
  ])("saves %j as %j", (typed, saved) => {
    expect(folderName(typed)).toBe(saved);
    if (saved) expect(pathProblem(saved)).toBeNull();
  });
});
