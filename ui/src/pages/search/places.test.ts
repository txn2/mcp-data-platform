import { describe, expect, it } from "vitest";

import { adminNavItems, accountNavItems, portalNavItems } from "@/components/layout/nav/navItems";
import { resolvePortal, type PortalAccess } from "@/lib/portalAccess";
import { isKnownRoute, KNOWN_ROUTES, redirectFor } from "@/lib/portalRoutes";
import { SEARCH_WORDS } from "@/pages/settings/searchWords";
import { SECTION_GROUPS, sectionPath, settingPath, type SectionId } from "@/pages/settings/sectionList";
import { matchPlaces, placesFor } from "./places";
import { OTHER_WORDS } from "./otherWords";

// The places of the portal that the search finds (#3640).

const full = resolvePortal(undefined);
const every = placesFor(full, true);
const first = (typed: string, among = every) => {
  const [p] = matchPlaces(among, typed);
  return p && `${p.label}, ${p.where}`;
};
const routeOf = (path: string) => path.split(/[?#]/)[0]!;

/** Fixed addresses that the search does not offer, each with the reason. */
const NOT_OFFERED: Record<string, string> = {
  "/search": "it is the search",
  "/knowledge/new": "it is the form of New page, which starts from Pages",
  "/admin/audit": "it is the Dashboard, by an older address",
};

describe("every fixed address", () => {
  it.each(KNOWN_ROUTES.filter((r) => !(r in NOT_OFFERED)))("%s is found by its name", (route) => {
    const place = every.find((p) => p.path === route);
    expect(place, `${route} is in no list of places: add it to its menu or tabs, or to NOT_OFFERED with the reason`).toBeDefined();
    expect(matchPlaces(every, place!.label)).toContain(place);
  });

  it("leaves out only what is still an address", () => {
    expect(Object.keys(NOT_OFFERED).filter((r) => !KNOWN_ROUTES.includes(r))).toEqual([]);
  });

  it.each(SECTION_GROUPS.flatMap((g) => Object.entries(g.sections)) as [SectionId, string][])("Settings, %s is found by its name, with each of its settings", (id, label) => {
    expect(matchPlaces(every, label).map((p) => p.path)).toContain(sectionPath(id));
    for (const s of SEARCH_WORDS[id].settings) expect(matchPlaces(every, s.label).map((p) => p.path)).toContain(settingPath(id, s.id));
  });

  it("opens a page, and none by an address that moved", () => {
    expect(every.map((p) => routeOf(p.path)).filter((r) => !isKnownRoute(r) || redirectFor(r))).toEqual([]);
  });

  it("is listed once under one name", () => {
    const keys = every.map((p) => `${p.path} ${p.label}`);
    expect(new Set(keys).size).toBe(keys.length);
  });

  it("has other words only where there is a place", () => {
    const paths = new Set(every.map((p) => p.path));
    expect(Object.keys(OTHER_WORDS).filter((path) => !paths.has(path))).toEqual([]);
  });
});

describe("what is typed", () => {
  it.each([
    ["Memory", "Memory, In Knowledge"],
    ["glossary", "Glossary, In Knowledge, Catalog"],
    ["trash", "Trash, In Assets"],
    ["smtp", "Email, In Settings"],
    ["captcha", "Bot protection, In Settings"],
    ["sender address", "Sender address, In Settings, Email"],
    ["delivery history", "Delivery history, In Admin, Dashboard"],
    ["storage", "Storage, In Admin"],
    ["my work", "My work, In Work"],
    ["possible dup", "Possible duplicates, In Assets"],
    ["knowledge trash", "Trash, In Knowledge"],
    ["  UNUSED ", "Unused, In Assets"],
  ])("%s leads to %s", (typed, to) => {
    expect(first(typed)).toBe(to);
  });

  it("puts a name before other words, and a page before a setting that fits as well", () => {
    const found = matchPlaces(every, "storage");
    const names = found.map((p) => p.label.toLowerCase().includes("storage"));
    expect(names.indexOf(false)).toBeGreaterThan(names.lastIndexOf(true));
    expect(found.slice(0, 2).map((p) => p.setting ?? false)).toEqual([false, false]);
  });

  it("does not find everything in a section by the name of the section", () => {
    expect(matchPlaces(every, "settings").every((p) => /settings/i.test(`${p.label} ${p.words}`))).toBe(true);
  });

  it("takes one letter for the start of a word, and nothing for nothing", () => {
    expect(matchPlaces(every, "o").every((p) => /(^|\s)o/i.test(p.label))).toBe(true);
    expect(matchPlaces(every, "  ")).toEqual([]);
    expect(matchPlaces(every, "qqqzzz")).toEqual([]);
  });
});

describe("what a person cannot open", () => {
  const people: [string, PortalAccess][] = [
    ["a member with everything", {}],
    ["an external person", { external: true, automations: false, sites: false, prompts: false, apis: "none", scratch_tables: "none", knowledge: "none", catalog: "none", memory: false, search: false, resources: "shared", feedback: false }],
    ["a person who only reads pages", { knowledge: "read", catalog: "none", memory: false, search: false }],
    ["a person with the catalog alone", { knowledge: "none", catalog: "read", memory: false, search: false }],
  ];

  it.each(people)("%s is offered nothing of the administration", (_, access) => {
    const places = placesFor(resolvePortal(access), false);
    expect(places.length).toBeGreaterThan(5);
    expect(places.filter((p) => p.path.startsWith("/admin") || p.setting || /Admin|In Settings/.test(p.where))).toEqual([]);
    expect(places.filter((p) => p.path === "/scratch-tables/reconcile")).toEqual([]);
  });

  it("follows what the persona has", () => {
    const paths = (access: PortalAccess, reviews = false) => placesFor(resolvePortal(access), false, reviews).map((p) => p.path);
    const outside = paths(people[1]![1]);
    for (const hidden of ["/projects", "/work", "/work#my-work", "/feedback#general", "/knowledge", "/knowledge/memory", "/automations", "/automations/runs", "/sites", "/prompts"]) expect(outside).not.toContain(hidden);
    expect(outside).toContain("/feedback#notifications");
    const reader = paths(people[2]![1]);
    expect(reader).toContain("/knowledge/pages");
    for (const hidden of ["/knowledge/catalog", "/knowledge/catalog/glossary", "/knowledge/memory", "/knowledge/changes"]) expect(reader).not.toContain(hidden);
    expect(paths(people[3]![1])).toContain("/knowledge/catalog/glossary");
    expect(paths(people[3]![1])).not.toContain("/knowledge/trash");
    expect(paths({}, true)).toContain("/knowledge/changes");
    expect(paths({})).not.toContain("/knowledge/changes");
  });

  it("holds every menu entry for an administrator", () => {
    const paths = every.map((p) => p.path);
    for (const item of [...portalNavItems, ...accountNavItems, ...adminNavItems]) expect(paths).toContain(item.path);
  });
});
