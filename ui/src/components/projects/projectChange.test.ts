import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectSummary } from "@/api/portal/hooks/projects";
import { changesOf, choicesOf, nameTaken, recentProjects, rememberProjects, sayChanged, sayChanges, tooManyProjects } from "./projectChange";

const on = (id: string) => ({ id, on: true });
const off = (id: string) => ({ id, on: false });

describe("what Add to project changes", () => {
  it("leaves out a tick that was cleared again, and adds before it takes out", () => {
    const asked = new Map([["a", false], ["b", true], ["c", true], ["d", false]]);
    expect(changesOf(asked, new Set(["a", "c"]))).toEqual([on("b"), off("a")]);
  });

  it("says on the button what it does", () => {
    expect(sayChanges([])).toBe("Add");
    expect(sayChanges([on("a")])).toBe("Add");
    expect(sayChanges([on("a"), on("b")])).toBe("Add to 2 projects");
    expect(sayChanges([off("a")])).toBe("Remove from 1 project");
    expect(sayChanges([on("a"), off("b"), off("c")])).toBe("Add to 1, remove from 2");
  });

  it("names the one project it changed", () => {
    const name = (id: string) => id.toUpperCase();
    expect(sayChanged([on("a")], name)).toBe("Added to A");
    expect(sayChanged([on("a"), on("b"), off("c")], name)).toBe("Added to 2 projects, removed from C");
    expect(sayChanged([off("a"), off("b")], name)).toBe("Removed from 2 projects");
  });

  it("adds to 20 at a time", () => {
    const some = (n: number) => Array.from({ length: n }, (_x, i) => on(`${i}`));
    expect(tooManyProjects([...some(20), off("x")])).toBe("");
    expect(tooManyProjects(some(23))).toBe("You can add to 20 projects at a time. Clear 3 to continue.");
  });
});

describe("the projects offered", () => {
  const projects = [
    { id: "b", name: "Store 10", parent_id: "hidden" },
    { id: "a", name: "store 2" },
    { id: "c", name: "Links", parent_id: "a" },
  ] as ProjectSummary[];

  it("puts one whose parent is not listed at the top", () => {
    expect(choicesOf(projects).map((c) => [c.id, c.in])).toEqual([["c", "a"], ["a", ""], ["b", ""]]);
  });

  it("refuses the same name only in the same place", () => {
    const choices = choicesOf(projects);
    expect(nameTaken(choices, " STORE 2 ", "")).toBe(true);
    expect(nameTaken(choices, "store 2", "a")).toBe(false);
  });
});

describe("the projects used recently", () => {
  let kept: Record<string, string>;
  beforeEach(() => {
    kept = {};
    vi.stubGlobal("localStorage", { getItem: (k: string) => kept[k] ?? null, setItem: (k: string, v: string) => { kept[k] = v; } });
    return () => vi.unstubAllGlobals();
  });

  it("keeps the last three, the newest first", () => {
    rememberProjects(["a", "b"]);
    rememberProjects(["c", "a"]);
    expect(recentProjects()).toEqual(["c", "a", "b"]);
    rememberProjects(["d"]);
    expect(recentProjects()).toEqual(["d", "c", "a"]);
  });

  it("has none when what is stored is not a list", () => {
    kept["portal-projects-added-to"] = "{nope";
    expect(recentProjects()).toEqual([]);
    kept["portal-projects-added-to"] = '{"a":1}';
    expect(recentProjects()).toEqual([]);
  });
});
