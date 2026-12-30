import { describe, expect, it } from "vitest";

import { EMPTY_LIST } from "@/lib/list";
import { askOf, askSummary, behind, cleared, dueOf, isChosen, openPart, readLook, statesOf, toLook } from "./address";
import { sayFilterInUse, FILTERS, withBelow } from "./filters";
import { groupItems, titleOf } from "./groups";
import type { WorkItem } from "@/api/portal/hooks/work";

describe("the address of the Work page (#3709)", () => {
  it("opens My work by due date, with the open states", () => {
    const look = readLook("/work");
    expect(look).toMatchObject({ part: "my-work", group: "due", days: 14, by: "person" });
    expect(statesOf(look.list)).toEqual(["backlog", "todo", "blocked"]);
    expect(toLook(look)).toBe("/work#my-work");
    expect(isChosen(look)).toBe(false);
  });

  it.each([
    "/work#my-work",
    "/work?group=state#my-work",
    "/work?by=project&days=30#summary",
    "/work?q=till&group=project&days=90&f.person=sam%40example.com&f.person=&f.state=closed&f.due=late&sort=-changed&page=2#all-work",
  ])("reads and writes %s", (address) => {
    const look = readLook(address);
    expect(readLook(toLook(look))).toEqual(look);
  });

  it("passes over what the page does not have", () => {
    const look = readLook("/work?group=person&days=11&by=team&f.due=someday&f.state=lost#my-work");
    expect(look).toMatchObject({ group: "due", days: 14, by: "person" });
    expect(dueOf(look.list)).toBe("");
    expect(statesOf(look.list)).toEqual(["backlog", "todo", "blocked"]);
    expect(readLook("/work#reports").part).toBe("my-work");
  });

  it("asks for the reader's own work on My work, and for closed work of the period only when it is shown", () => {
    const open = askOf(readLook("/work"));
    expect([open.state.filters.person, open.state.filters.state, open.own, open.state.sort]).toEqual([["me"], ["backlog", "todo", "blocked"], "group=due", { key: "due", dir: "asc" }]);
    const all = askOf(readLook("/work?f.state=closed&f.person=&group=none&days=30#all-work"));
    expect([all.state.filters.person, all.state.filters.state, all.own]).toEqual([[""], ["closed"], "closed_in=30d"]);
  });

  it("asks the summary with the search and the projects, whatever else a link says", () => {
    const q = new URLSearchParams(askSummary(readLook("/work?q=till&f.project=p1&f.person=x&f.state=todo&days=7#summary")));
    expect([q.get("q"), q.getAll("f.project"), q.has("f.person"), q.has("f.state"), q.get("closed_in")]).toEqual(["till", ["p1"], false, false, "7d"]);
  });

  it("leads from each number to the items it counts", () => {
    const people = readLook("/work?q=till&f.project=p1&days=30#summary");
    expect(behind(people, "blocked", "sam@example.com")).toBe("/work?group=project&days=30&q=till&f.project=p1&f.person=sam%40example.com&f.state=blocked#all-work");
    expect(behind(people, "late", "")).toBe("/work?group=project&days=30&q=till&f.project=p1&f.person=&f.due=late#all-work");
    expect(behind(people, "open")).toBe("/work?days=30&q=till&f.project=p1#all-work");
    const projects = readLook("/work?by=project#summary");
    expect(behind(projects, "closed", "p2")).toBe("/work?group=state&f.project=p2&f.state=closed#all-work");
    expect(behind(projects, "todo")).toBe("/work?group=state&f.state=todo#all-work");
  });

  it("starts another part without filters but with the period, and clears without touching the order", () => {
    const look = readLook("/work?q=a&f.state=blocked&days=30&sort=title&group=none#all-work");
    expect(openPart(look, "summary")).toMatchObject({ part: "summary", days: 30, list: EMPTY_LIST });
    expect(cleared(look)).toMatchObject({ group: "none", list: { q: "", filters: {}, sort: { key: "title", dir: "asc" } } });
    expect(isChosen(look)).toBe(true);
  });
});

describe("the project filter", () => {
  const options = [{ value: "a", depth: 0 }, { value: "a1", depth: 1 }, { value: "a11", depth: 2 }, { value: "a2", depth: 1 }, { value: "b", depth: 0 }];
  it.each([
    ["takes a project with the ones below it", [], ["a"], ["a", "a1", "a11", "a2"]],
    ["gives them up together", ["a", "a1", "a11", "a2", "b"], ["a1", "a11", "a2", "b"], ["b"]],
    ["gives up one below by itself", ["a", "a1", "a11", "a2"], ["a", "a1", "a11"], ["a", "a1", "a11"]],
    ["takes one below with its own", ["b"], ["b", "a1"], ["b", "a1", "a11"]],
    ["is cleared", ["a", "a1"], ["a1"], ["a1"].filter(() => false)],
    ["keeps what it does not know", ["x"], [], []],
  ])("%s", (_, was, now, want) => expect(withBelow(was, now, options)).toEqual(want));

  it("says two by name and more by how many", () => {
    const project = FILTERS.find((f) => f.id === "project")!;
    const names = [{ value: "a", label: "Stores" }, { value: "b", label: "Web" }];
    expect(sayFilterInUse(project, ["a", "b"], names)).toBe("Stores or Web");
    expect(sayFilterInUse(project, ["a", "b", "c"], names)).toBe("3 projects");
    expect(sayFilterInUse(project, ["gone"], names)).toBe("gone");
  });
});

describe("the headings of a list", () => {
  const items = ["1", "2", "3", "4"].map((id) => ({ id }) as WorkItem);
  const groups = [{ key: "late", count: 2 }, { key: "today", count: 3 }, { key: "none", count: 1 }];
  const shown = (from: number, all = items) => groupItems(all, groups, from, (g) => titleOf(g, "")).map((g) => [g.title, g.count, g.items.map((x) => x.id).join("")]);

  it("cuts a page where each heading ends, with the count of every page", () => {
    expect(shown(0)).toEqual([["Overdue", 2, "12"], ["Today", 3, "34"]]);
    expect(shown(4, items.slice(0, 2))).toEqual([["Today", 3, "1"], ["No due date", 1, "2"]]);
  });

  it("keeps an item that the count did not have, and draws one without headings", () => {
    expect(shown(4, items.slice(0, 3))).toEqual([["Today", 3, "1"], ["No due date", 1, "23"]]);
    expect(groupItems(items, [], 0, () => "x")).toMatchObject([{ title: "", count: 4 }]);
    expect(groupItems([], [], 0, () => "x")).toEqual([]);
  });

  it("names people, projects, states and nobody", () => {
    const above = { p2: "Stores" };
    const named = [{ key: "", count: 1 }, { key: "ME@example.com", label: "Sam", count: 1 }, { key: "a@example.com", label: "Ana", count: 1 }, { key: "p2", label: "Till", count: 1 }, { key: "todo", count: 1 }, { key: "x@example.com", count: 1 }];
    expect(named.map((g) => titleOf(g, "me@example.com", above))).toEqual(["Not assigned", "You", "Ana", "Stores › Till", "To Do", "x@example.com"]);
  });
});
