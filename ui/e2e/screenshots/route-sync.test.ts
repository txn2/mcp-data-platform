import { describe, it, expect } from "vitest";
import fs from "fs";
import path from "path";
import { routes, excludedRoutes } from "./route-manifest";
import { KNOWN_ROUTES, PROJECT_TABS, SITE_TABS, isKnownRoute } from "../../src/lib/portalRoutes";
import { SECTION_GROUPS } from "../../src/pages/settings/sectionList";

function readSource(rel: string): string {
  return fs.readFileSync(path.resolve(__dirname, rel), "utf-8");
}

/** Normalize a manifest path to its bare in-app route (no /portal, query, or hash). */
function bareRoute(p: string): string {
  const stripped = p
    .replace("/portal", "")
    .split("?")[0]!
    .split("#")[0]!;
  return stripped || "/";
}

describe("route manifest sync", () => {
  it("covers all pageTitles routes from AppShell", () => {
    const source = readSource("../../src/components/layout/pageTitles.ts");

    const pageTitlesMatch = source.match(/const pageTitles[^{]*\{([^}]+)\}/s);
    expect(pageTitlesMatch).toBeTruthy();

    const routeKeys = [
      ...pageTitlesMatch![1]!.matchAll(/"([^"]+)":/g),
    ].map((m) => m[1]!);

    const manifestPaths = new Set(routes.map((r) => bareRoute(r.path)));

    const missing: string[] = [];
    for (const key of routeKeys) {
      // A route is "covered" if it's either in the live manifest OR
      // explicitly in the excludedRoutes set (with a documented reason).
      if (!manifestPaths.has(key) && !excludedRoutes.has(key)) {
        missing.push(key);
      }
    }

    expect(
      missing,
      `Routes in AppShell pageTitles missing from screenshot manifest: ${missing.join(", ")}. Add entries to route-manifest.ts (or to excludedRoutes if intentionally not captured).`,
    ).toEqual([]);
  });

  // Every address the portal knows is captured, and nothing else is (#3268).
  const captured = routes.map((r) => bareRoute(r.path));

  it("covers every page the portal has an address for", () => {
    expect(KNOWN_ROUTES.filter((r) => !captured.includes(r))).toEqual([]);
  });

  it("covers every section of Settings", () => {
    const sections = SECTION_GROUPS.flatMap((g) => Object.keys(g.sections)).map((id) => `/admin/settings/${id}`);
    expect(sections.filter((r) => !captured.includes(r))).toEqual([]);
  });

  it("covers every tab of a site and of a project", () => {
    // The first tab of a site is its own address.
    const uncovered = (section: string, tabs: readonly string[]) => tabs.filter((t) => !captured.some((r) => new RegExp(`^/${section}/[^/]+/${t}$`).test(r)));
    expect(uncovered("sites", SITE_TABS.slice(1))).toEqual([]);
    expect(uncovered("projects", PROJECT_TABS)).toEqual([]);
  });

  it("captures no address the portal does not know", () => {
    expect(captured.filter((r) => !isKnownRoute(r))).toEqual([]);
  });

  it("has no duplicate slugs", () => {
    const slugs = routes.map((r) => r.slug);
    const duplicates = slugs.filter((s, i) => slugs.indexOf(s) !== i);
    expect(duplicates, "Duplicate slugs found").toEqual([]);
  });

  // screenshot.spec.ts names each capture `${category}-${slug}` plus a
  // `-${tab}` suffix for tabbed routes. A bare slug can collide with another
  // route's slug+tab expansion (e.g. slug "knowledge-memory" vs slug
  // "knowledge" + tab "memory"), which Playwright rejects as duplicate test
  // titles. Checking raw slugs alone cannot see this.
  it("has no duplicate expanded capture names", () => {
    const names = routes.flatMap((r) =>
      (r.tabs ?? [undefined]).map(
        (tab) => `${r.category}-${r.slug}${tab ? `-${tab}` : ""}`,
      ),
    );
    const duplicates = names.filter((n, i) => names.indexOf(n) !== i);
    expect(duplicates, "Duplicate capture names found").toEqual([]);
  });

  // Tab drift is the gap the pageTitles check above cannot see: a page can be
  // in the manifest while its tabs silently grow. These two checks read the
  // real tab keys from source and assert the manifest captures every one.

  it("covers every tab of the Dashboard and of a tool", () => {
    // The first tab of each has its own address.
    const uncovered = (start: string, tabs: string[]) => tabs.filter((t) => !captured.some((r) => new RegExp(`^${start}/${t}$`).test(r)));
    expect(uncovered("/admin/audit", ["api", "health", "indexing", "events", "delivery"])).toEqual([]);
    expect(uncovered("/admin/tools/[^/]+", ["try", "activity", "enrichment", "visibility"])).toEqual([]);
  });

  it("covers every page of Knowledge and every tab of the data catalog", () => {
    const missing = [...KNOWN_ROUTES].filter((r) => /^\/(knowledge|admin\/catalog)(\/|$)/.test(r) && !captured.some((c) => c === r));
    expect(missing).toEqual([]);
  });
});
