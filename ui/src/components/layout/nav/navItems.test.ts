import { describe, it, expect } from "vitest";
import {
  adminNavItems,
  isNavActive,
  portalNavItems,
  SECTION_GROUPS,
  adminNavGroups,
} from "./navItems";

describe("isNavActive", () => {
  it("keeps Projects marked on the page of an attribute's value", () => {
    expect(isNavActive("/projects", "/attributes/client-project/phase/build")).toBe(true);
    expect(isNavActive("/projects", "/projects/prj_1/work?view=list")).toBe(true);
    expect(isNavActive("/projects", "/projection")).toBe(false);
  });

  it("lights Assets across the collections and viewer routes it owns", () => {
    for (const route of [
      "/assets",
      "/collections",
      "/collections/col-1",
      "/assets/ast-1",
      "/shared/assets/ast-1",
      "/unused",
      "/duplicates",
      "/trash",
    ]) {
      expect(isNavActive("/assets", route), route).toBe(true);
    }
  });

  // Home is the portal root alone (#2504): a deeper path is another section.
  it("lights Home only on the portal root", () => {
    expect(isNavActive("/", "/")).toBe(true);
    expect(isNavActive("/", "/?x=1")).toBe(true);
    expect(isNavActive("/", "/assets")).toBe(false);
    expect(isNavActive("/", "/collections")).toBe(false);
  });

  it("lights admin Assets across the admin collection routes (#1292)", () => {
    for (const route of [
      "/admin/assets",
      "/admin/assets/ast-1",
      "/admin/collections",
      "/admin/collections/col-1",
    ]) {
      expect(isNavActive("/admin/assets", route), route).toBe(true);
    }
    expect(isNavActive("/admin/assets", "/admin/resources")).toBe(false);
  });

  it("does not light Assets for a section that merely starts with a slash", () => {
    expect(isNavActive("/", "/resources")).toBe(false);
  });

  it("keeps Knowledge lit on its addressable page routes", () => {
    expect(isNavActive("/knowledge", "/knowledge")).toBe(true);
    expect(isNavActive("/knowledge", "/knowledge/pages")).toBe(true);
    expect(isNavActive("/knowledge", "/knowledge/pages/kp-1")).toBe(true);
  });

  it("matches the sections that own no deeper routes exactly", () => {
    expect(isNavActive("/admin", "/admin")).toBe(true);
    // /admin/tools is the Tools item's route, not the Dashboard's.
    expect(isNavActive("/admin", "/admin/tools")).toBe(false);
    expect(isNavActive("/prompts", "/prompts/pr-1")).toBe(false);
  });

  it("still matches when the route carries a query string or hash", () => {
    // The Tools deep link (#859): an unstripped "?selected=..." used to match
    // no item at all, so the rail lost its highlight until the next refresh.
    expect(isNavActive("/admin/tools", "/admin/tools?selected=x&tab=tryit")).toBe(true);
    expect(isNavActive("/knowledge", "/knowledge#insights")).toBe(true);
  });

  it("compares a hash-addressed item against the whole path", () => {
    expect(isNavActive("/admin/settings#smtp", "/admin/settings#smtp")).toBe(true);
    expect(isNavActive("/admin/settings#smtp", "/admin/settings#alerts")).toBe(false);
  });

  it("does not let the reference route light the APIs item, or the reverse", () => {
    // "/admin/apis" and "/admin/api-reference" are two sections whose paths
    // share a prefix (#1742). Neither is a route beneath the other.
    expect(isNavActive("/admin/apis", "/admin/api-reference")).toBe(false);
    expect(isNavActive("/admin/api-reference", "/admin/apis")).toBe(false);
    expect(isNavActive("/admin/api-catalogs", "/admin/api-reference")).toBe(false);
  });

  it("lights exactly one item for any route the rail offers", () => {
    const items = [...portalNavItems, ...adminNavItems];
    for (const item of items) {
      const lit = items.filter((i) => isNavActive(i.path, item.path));
      expect(lit.map((i) => i.path), item.path).toEqual([item.path]);
    }
  });
});

describe("the sections", () => {
  it("each say in one sentence what they are for, and belong to a subject", () => {
    for (const s of portalNavItems) {
      expect(s.purpose, s.path).toMatch(/^[A-Z].*\.$/);
      expect(SECTION_GROUPS, s.path).toContain(s.group);
    }
  });

  it("offers administration to administrators alone, every page of it once", () => {
    expect(portalNavItems.some((i) => i.path.startsWith("/admin"))).toBe(false);
    const paths = adminNavItems.map((i) => i.path);
    expect(new Set(paths).size).toBe(paths.length);
    expect(adminNavItems[0]?.label).toBe("Dashboard");
  });

  it("no two names in one subject share an icon", () => {
    for (const g of adminNavGroups) expect(new Set(g.items.map((i) => i.icon)).size, g.label).toBe(g.items.length);
    expect(new Set(portalNavItems.map((i) => i.icon)).size).toBe(portalNavItems.length);
  });
});
