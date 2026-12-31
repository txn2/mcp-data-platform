import { describe, expect, it } from "vitest";

import { FULL_PORTAL, type ResolvedPortal } from "@/lib/portalAccess";
import { WIDGETS } from "../widgets/contract";
import { added, allowed, choicesFor, choicesInTitle, defaultsFor, isChanged, merged, named, plain, resetOne, same, settingsOf, specOf, stepped, withSetting, withWidth, without } from "./arrangement";
import { WIDGET_ICONS } from "./icons";

const HOME = defaultsFor(false);
const kinds = (items: { kind: string }[]) => items.map((it) => it.kind).join(" ");
const EXTERNAL: ResolvedPortal = { ...FULL_PORTAL, external: true, assets: "shared", prompts: false, automations: false, sites: false, knowledge: "none" };

it("has a picture for every widget of the list", () => {
  expect(WIDGETS.filter((w) => !WIDGET_ICONS[w.icon])).toEqual([]);
  expect(WIDGETS).toHaveLength(17);
});

describe("settings", () => {
  it("keeps only what differs from the default", () => {
    const eight = withSetting(HOME, "waiting-1", "n", 8);
    expect(eight[0]!.settings).toEqual({ n: 8 });
    expect(settingsOf(eight[0]!)).toMatchObject({ n: 8, hide: false });
    const back = withSetting(eight, "waiting-1", "n", 5);
    expect(same(back, HOME)).toBe(true);
    expect(plain(back)[0]).toEqual({ kind: "waiting", column: 0, width: 4 });
  });

  it("takes the kinds in another order for the same ones", () => {
    const all = settingsOf(HOME[3]!).kinds as string[];
    expect(same(withSetting(HOME, "recent-1", "kinds", [...all].reverse()), HOME)).toBe(true);
  });

  it("resets one widget to its settings and the width of the default Home", () => {
    const wide = withWidth(withSetting(HOME, "calendar-1", "view", "week"), "calendar-1", 6);
    expect(wide[1]).toMatchObject({ column: 0, width: 6 });
    expect(isChanged(wide[1]!, HOME)).toBe(true);
    expect(resetOne(wide, "calendar-1", HOME)[1]).toMatchObject({ width: 2, settings: {} });
    expect(HOME.every((it) => !isChanged(it, HOME))).toBe(true);
    // Favorites is wider on the default Home than when it is added.
    expect(resetOne(withWidth(HOME, "favorites-1", 2), "favorites-1", HOME).find((it) => it.id === "favorites-1")!.width).toBe(4);
    expect(specOf("favorites")!.width).toBe(2);
  });

  it("says in the title what differs, but not a number or an order", () => {
    const projects = { kind: "projects", column: 0, width: 2 as const, settings: { show: "lead", sort: "late", n: 8 } };
    expect(choicesInTitle(projects)).toEqual(["You lead"]);
    expect(choicesInTitle({ ...projects, settings: {} })).toEqual([]);
  });
});

describe("the order", () => {
  it("moves one place among the widgets in sight, and leaves the others where they are", () => {
    const sight = HOME.filter((it) => !["shared", "drafts"].includes(it.kind));
    const down = stepped(HOME, sight, "projects-1", 1);
    expect(kinds(down)).toBe("waiting calendar work recent favorites shared projects drafts shared_sites");
    expect(stepped(HOME, sight, "waiting-1", -1)).toBe(HOME);
    expect(stepped(HOME, sight, "shared_sites-1", 1)).toBe(HOME);
  });

  it("keeps a widget the person may not see now", () => {
    const sight = HOME.filter((it) => it.kind !== "projects");
    expect(kinds(merged(HOME, [...sight].reverse()))).toBe("shared_sites drafts favorites shared projects recent work calendar waiting");
  });

  it("tells two widgets of one kind apart, also after one is removed", () => {
    const three = added(added(added([], "projects", 0), "projects", 2), "projects", 4);
    expect(three.map((it) => it.id)).toEqual(["projects-1", "projects-2", "projects-3"]);
    const again = added(without(three, "projects-2"), "projects", 0);
    expect(new Set(again.map((it) => it.id)).size).toBe(3);
    expect(named([{ kind: "work", column: 0, width: 2 }, { id: "work-1", kind: "work", column: 2, width: 2 }]).map((it) => it.id)).toEqual(["work-2", "work-1"]);
  });
});

describe("what a person has", () => {
  it("is every widget with every section, and four from outside", () => {
    expect(WIDGETS.filter((w) => allowed(w.kind, FULL_PORTAL))).toHaveLength(17);
    expect(kinds(WIDGETS.filter((w) => allowed(w.kind, EXTERNAL)))).toBe("waiting recent favorites shared shared_sites");
    expect(allowed("weather", FULL_PORTAL)).toBe(false);
  });

  it("follows the sections of the persona", () => {
    const less = { ...FULL_PORTAL, automations: false, assets: "shared" as const };
    expect(kinds(WIDGETS.filter((w) => !allowed(w.kind, less)))).toBe("drafts assets automations applications");
    const recent = specOf("recent")!.settings[0]!;
    expect(choicesFor(recent, less).map((c) => c.value)).not.toContain("automation");
    expect(choicesFor(recent, EXTERNAL).map((c) => c.value)).toEqual(["asset", "collection", "view", "file"]);
  });
});
