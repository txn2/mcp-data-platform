import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, it, expect } from "vitest";
import { isCollapsingRoute, canonicalRoute, isAdminRoute, isInSection, isKnownRoute, isServedRoute, KNOWN_ROUTES, PROJECT_TABS, redirectFor } from "./portalRoutes";

describe("isKnownRoute", () => {
  it("recognizes a section index and its detail alike", () => {
    expect(isKnownRoute("/profile")).toBe(true);
    expect(isKnownRoute("/automations")).toBe(true);
    expect(isKnownRoute("/automations/script-001")).toBe(true);
    expect(isKnownRoute("/admin/calls/call-1")).toBe(true);
    expect(isKnownRoute("/collections/c-1/assets/a-1")).toBe(true);
    expect(isKnownRoute("/projects/prj_1/knowledge/kp_1")).toBe(true);
    expect(isKnownRoute("/projects/prj_1/timeline")).toBe(true);
    expect(isKnownRoute("/projects/prj_1/knowledge/kp_1/history")).toBe(false);
    expect(isKnownRoute("/attributes/client-project/billing-code/ACME-2041")).toBe(true);
    expect(isKnownRoute("/attributes/client-project")).toBe(false);
    // Each folder of a project's Resources tab is its own address (#2996).
    expect(isKnownRoute("/projects/prj_1/resources/designs/logos")).toBe(true);
    expect(isKnownRoute("/projects/prj_1/resources/")).toBe(false);
  });

  // The bug this module exists for: a path that renders no page and no request.
  it("refuses a path the shell renders nothing for", () => {
    expect(isKnownRoute("/nonesuch")).toBe(false);
    expect(isKnownRoute("/knowledge/tags")).toBe(false);
    expect(isKnownRoute("/admin/nonesuch")).toBe(false);
  });

  // A section index with a trailing slash is not the detail of a record whose
  // id is the empty string, and must not be treated as one.
  it("does not read a trailing slash as an identifier", () => {
    expect(isKnownRoute("/automations/")).toBe(false);
    expect(isKnownRoute("/assets/")).toBe(false);
  });

  it("does not let a detail pattern swallow a deeper path", () => {
    expect(isKnownRoute("/collections/c-1/nonesuch")).toBe(false);
    expect(isKnownRoute("/automations/script-001/nonesuch")).toBe(false);
    expect(isKnownRoute("/admin/automations/script-001/nonesuch")).toBe(false);
  });

  // One managed resource (#1470), in both sections that list resources. A
  // resource had no address at all before: it opened in a dialog over the
  // library, so it could not be linked to, bookmarked or reloaded.
  it("recognizes one resource in either section", () => {
    expect(isKnownRoute("/resources/res-1")).toBe(true);
    expect(isKnownRoute("/admin/resources/res-1")).toBe(true);
    expect(isKnownRoute("/resources/res-1/nonesuch")).toBe(false);
    expect(isKnownRoute("/resources/")).toBe(false);
  });

  // One run of one script (#1405), which is the address the cross-script Runs
  // listing links to.
  it("recognizes a run under its script", () => {
    expect(isKnownRoute("/automations/script-001/runs/run-042")).toBe(true);
    // The administrator's section links to the same shape (#1407).
    expect(isKnownRoute("/admin/automations/script-001/runs/run-042")).toBe(true);
  });
});

describe("canonicalRoute", () => {
  it("sends a surface that moved to where it lives now", () => {
    expect(canonicalRoute("/shared")).toBe("/assets");
    expect(canonicalRoute("/knowledge-pages")).toBe("/knowledge/pages");
    expect(canonicalRoute("/my-knowledge")).toBe("/knowledge/insights");
    expect(canonicalRoute("/admin/knowledge")).toBe("/knowledge/insights");
  });

  // The reported path (#1359). Assets have their own path since Home took the
  // portal root (#2504), and the typed form with a trailing slash lands there.
  it("sends the guessed assets path to the page the assets are on", () => {
    expect(isKnownRoute("/assets")).toBe(true);
    expect(canonicalRoute("/assets")).toBeNull();
    expect(canonicalRoute("/assets/")).toBe("/assets");
  });

  it("knows Home and the tidying views (#2504, #2509)", () => {
    for (const route of ["/", "/unused", "/duplicates", "/trash"]) {
      expect(isKnownRoute(route), route).toBe(true);
    }
  });

  it("drops a trailing slash from a route that exists without one", () => {
    expect(canonicalRoute("/automations/")).toBe("/automations");
    expect(canonicalRoute("/admin/tools/")).toBe("/admin/tools");
    expect(canonicalRoute("/collections/c-1/")).toBe("/collections/c-1");
  });

  it("leaves a route that is already canonical alone", () => {
    expect(canonicalRoute("/")).toBeNull();
    expect(canonicalRoute("/automations")).toBeNull();
    expect(canonicalRoute("/automations/script-001")).toBeNull();
  });

  // #1912: the section moved, and a link built under the old prefix (a mailed
  // failed-run link, a bookmark) lands on the same page.
  it("sends every path under the old scripts section to the same path under automations", () => {
    expect(canonicalRoute("/scripts")).toBe("/automations");
    expect(canonicalRoute("/scripts/script-001")).toBe("/automations/script-001");
    expect(canonicalRoute("/scripts/script-001/runs/run-042")).toBe(
      "/automations/script-001/runs/run-042",
    );
    expect(canonicalRoute("/admin/scripts")).toBe("/admin/automations");
    expect(canonicalRoute("/admin/scripts/script-001")).toBe("/admin/automations/script-001");
    expect(canonicalRoute("/admin/scripts/script-001/runs/run-042")).toBe(
      "/admin/automations/script-001/runs/run-042",
    );
    expect(canonicalRoute("/scripts/")).toBe("/automations");
    // A prefix is a whole segment: a path that merely starts with the letters
    // is not under the section.
    expect(canonicalRoute("/scriptsx")).toBeNull();
  });

  // An unknown path is a not-found page. Redirecting it would land the reader
  // somewhere they did not ask for and tell them nothing about what failed.
  it("does not invent a destination for a path with no page", () => {
    expect(canonicalRoute("/nonesuch")).toBeNull();
    expect(canonicalRoute("/nonesuch/")).toBeNull();
  });
});

describe("isAdminRoute", () => {
  it("claims the admin section and nothing that merely starts with its letters", () => {
    expect(isAdminRoute("/admin")).toBe(true);
    expect(isAdminRoute("/admin/tools")).toBe(true);
    expect(isAdminRoute("/administrators")).toBe(false);
    expect(isAdminRoute("/automations")).toBe(false);
  });
});

// The drift gate. This module decides whether a path renders a page or renders
// "no such page", and it is a hand-kept list, so a route added to the shell and
// not added here would turn a working page into a refusal — the same class of
// silent wrong answer that #1359 is about, pointed the other way.
//
// So the routes are read back out of the source that renders them. Every path
// the shell or a section component matches on has to be one this module knows.
describe("the routes the shell renders", () => {
  // Users and Personas are left out: their patterns take any word for a tab, and
  // the table names the tabs there are.
  const SOURCES = [
    "../components/layout/AppShell.tsx",
    "../components/layout/PortalPages.tsx",
    "../components/layout/AdminPages.tsx",
    "../pages/activity/ActivityRoutes.tsx",
    "../pages/activity/routes.ts",
    "../pages/applications/ApplicationRoutes.tsx",
    "../pages/attributes/valueAddress.ts",
    "../pages/automations/AutomationRoutes.tsx",
    "../pages/calls/CallRoutes.tsx",
    "../pages/assets/admin/AdminCollectionRoutes.tsx",
    "../pages/knowledge/KnowledgeRoutes.tsx",
    "../pages/secrets/AdminSecretRoutes.tsx",
    "../pages/sessions/SessionRoutes.tsx",
    "../pages/tools/ToolRoutes.tsx",
    "../pages/webhooks/WebhookRoutes.tsx",
  ];

  // Comments are stripped before the scan: they discuss routes ("the matches
  // below are exact, route === \"/x\"") and a gate that reads prose as source
  // fails on the prose rather than on a real gap.
  function read(rel: string): string {
    const text = readFileSync(fileURLToPath(new URL(rel, import.meta.url)), "utf8");
    return text.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  }

  // sampleOf turns a route pattern into a path that matches it: the capture is
  // an identifier, and an identifier is what a reader's URL carries.
  function sampleOf(pattern: string): string {
    return pattern
      .replace(/^\/\^/, "")
      .replace(/\$\/$/, "")
      .replace(/\\\//g, "/")
      .replace(/\(\?:([^()]*(?:\([^()]*\))?[^()]*)\)\?/g, "$1")
      .replace(/\(\[\^\/\]\+\)|\(\.\+\)|\[\^\/\]\+|\.\+/g, "sample")
      // Of the words a part can be, the first.
      .replace(/\(([a-z]+)(?:\|[a-z|]+)?\)/g, "$1");
  }

  const literals = new Set<string>();
  const samples = new Set<string>();
  const sections = new Set<string>();
  for (const source of SOURCES) {
    const text = read(source);
    // `route === "/x"`, and the route constants the Activity section exports.
    for (const m of text.matchAll(/route === "(\/[^"]*)"/g)) literals.add(m[1]!);
    // The shell's own table: `at: "/x"` for one address, `under("/x")` for a section.
    for (const m of text.matchAll(/\bat: "(\/[^"]*)"/g)) literals.add(m[1]!);
    for (const m of text.matchAll(/\bunder\(([^)]*)\)/g)) for (const path of m[1]!.matchAll(/"(\/[^"]*)"/g)) sections.add(path[1]!);
    // The admin section resolves an exact path through a keyed table rather
    // than a run of comparisons, so its keys are routes too.
    for (const m of text.matchAll(/^\s*\["(\/[^"]*)",/gm)) literals.add(m[1]!);
    for (const m of text.matchAll(/^export const [A-Z_]+ = "(\/[^"]*)";$/gm)) {
      literals.add(m[1]!);
    }
    // A table of lists by address, as Knowledge has: `"/x": [...]`.
    for (const m of text.matchAll(/^\s*"(\/[^"]*)": \[/gm)) literals.add(m[1]!);
    // The detail patterns, which are always anchored regex literals.
    for (const m of text.matchAll(/\/\^\\\/[^\n]*?\$\//g)) samples.add(sampleOf(m[0]!));
  }

  it("finds the routes it is checking, so an empty pass cannot look green", () => {
    expect(literals.size).toBeGreaterThan(30);
    expect(samples.size).toBeGreaterThan(12);
    expect(sections.size).toBeGreaterThan(6);
  });

  it.each([...literals].sort())("renders %s, so the table knows it", (route) => {
    expect(isKnownRoute(route)).toBe(true);
  });

  it.each([...sections].sort())("knows an address under %s", (section) => {
    expect(KNOWN_ROUTES.some((r) => isInSection(r, section)) || isKnownRoute(`${section}/sample/sample/sample`)).toBe(true);
  });

  it.each([...samples].sort())("renders %s, so the table knows it", (route) => {
    expect(isKnownRoute(route)).toBe(true);
  });
});

describe("redirectFor", () => {
  it("carries the query string and hash of a moved path to its new place", () => {
    expect(redirectFor("/scripts/script-001/runs/run-042?x=1#source")).toBe(
      "/automations/script-001/runs/run-042?x=1#source",
    );
    expect(redirectFor("/admin/scripts#runs")).toBe("/admin/automations#runs");
  });

  // My work is a tab of the Inbox (#3639).
  it.each([
    ["/my-work", "/work#my-work"],
    ["/my-work/", "/work#my-work"],
    ["/my-work?q=figures&late=1&project=prj_web&group=state", "/work?q=figures&f.due=late&f.due=today&f.project=prj_web&group=state#my-work"],
    ["/feedback#work", "/work#my-work"],
    ["/feedback?blocked=1&project=prj_web&project=prj_report&group=day#work", "/work?f.state=blocked&f.project=prj_web&f.project=prj_report#my-work"],
  ])("sends %s to the tab with the same filters", (from, to) => {
    expect(redirectFor(from)).toBe(to);
    expect(redirectFor(to)).toBeNull();
  });

  // The email about insights that wait leads to #review (#803).
  it.each([
    ["/knowledge#review", "/knowledge/insights?of=review"],
    ["/knowledge#insights", "/knowledge/insights"],
    ["/knowledge#memory", "/knowledge/memory"],
    ["/knowledge#changesets", "/knowledge/changes"],
    ["/knowledge#knowledge", "/knowledge"],
    ["/knowledge/catalog#tables", "/knowledge/catalog"],
    ["/knowledge/catalog#glossary", "/knowledge/catalog/glossary"],
    ["/knowledge/catalog#tags", "/knowledge/catalog/tags"],
    ["/knowledge/catalog#domains", "/knowledge/catalog/domains"],
    ["/knowledge/catalog#data-products", "/knowledge/catalog/data-products"],
    ["/knowledge/catalog?ref=mcp%3Atag%3Apii#tags", "/knowledge/catalog?ref=mcp%3Atag%3Apii"],
    ["/admin/catalog#scans", "/admin/catalog"],
    ["/admin/catalog#settings", "/admin/catalog/settings"],
    ["/admin/catalog#documents", "/admin/catalog/descriptions"],
    ["/admin/catalog?tab=import", "/admin/catalog/import"],
  ])("sends the old tab %s to %s", (from, to) => {
    expect(redirectFor(from)).toBe(to);
    expect(redirectFor(to)).toBeNull();
    expect(isKnownRoute(to.split("?")[0]!)).toBe(true);
  });

  it.each([
    ["/applications?show=attention", "/applications?f.attention=yes"],
    ["/applications?project=prj-1&project=prj-2", "/applications?f.project=prj-1&f.project=prj-2"],
    ["/applications?attr=client.region:is:North|South&q=shop", "/applications?q=shop&f.attr.client.region=North&f.attr.client.region=South"],
    ["/applications?attr=client.region:set", "/applications?old=client.region"],
  ])("keeps what an old address of the applications looked for: %s", (from, to) => {
    expect(redirectFor(from)).toBe(to);
    expect(redirectFor(to)).toBeNull();
  });

  it.each([
    ["/projects/prj_1/knowledge/kp_1/edit", "/projects/prj_1/knowledge/kp_1?edit=1"],
    ["/projects?attr=client-project.phase:set&q=shop", "/projects?q=shop&old=client-project.phase"],
    ["/projects?attr=client-project.phase:not_set", "/projects?f.a%3Aclient-project.phase="],
    ["/projects?attr=client-project.budget:between:100..200", "/projects?f.a%3Aclient-project.budget=100..200"],
    ["/projects?attr=client-project.start:after:2026-01-01", "/projects?f.a%3Aclient-project.start=2026-01-01.."],
    ["/projects?attr=client-project.phase:is:build|plan&q=shop", "/projects?q=shop&f.a%3Aclient-project.phase=build&f.a%3Aclient-project.phase=plan"],
  ])("keeps what an old address of a project named: %s", (from, to) => {
    expect(redirectFor(from)).toBe(to);
    expect(redirectFor(to)).toBeNull();
  });

  it("keeps the library whose older versions an old address of the automations looked for (#3252)", () => {
    expect(redirectFor("/automations?behind_on=dates")).toBe("/automations?f.behind_on=dates");
    expect(redirectFor("/admin/scripts?behind_on=dates")).toBe("/admin/automations?f.behind_on=dates");
    expect(redirectFor("/automations?f.behind_on=dates")).toBeNull();
  });

  it("keeps which project the old address of the sites named", () => {
    expect(redirectFor("/sites?project=prj-1&sub=1&q=shop")).toBe("/sites?q=shop&f.project=prj-1");
    expect(redirectFor("/sites?q=shop&f.project=prj-1")).toBeNull();
  });

  // The tabs of the Dashboard were named in the hash, and the emails about alerts lead to them.
  it.each([
    ["/admin#health", "/admin/audit/health"],
    ["/admin/audit#apigateway", "/admin/audit/api"],
    ["/admin/audit?tool=trino_query#events", "/admin/audit/events?f.tool=trino_query"],
    ["/admin/audit?channel=ops-alerts#delivery", "/admin/audit/delivery?f.ch=ops-alerts"],
    ["/admin/audit#notifications", "/admin/audit/delivery"],
    ["/admin/tools?selected=trino_query", "/admin/tools/trino_query"],
    ["/admin/tools?selected=trino_query&tab=tryit", "/admin/tools/trino_query/try"],
    ["/admin/tools?selected=trino_query&tab=visibility", "/admin/tools/trino_query/visibility"],
    ["/admin/tools?selected=trino_query&tab=gone", "/admin/tools/trino_query"],
  ])("sends %s of the operations pages to %s", (from, to) => {
    expect(redirectFor(from)).toBe(to);
    expect(redirectFor(to)).toBeNull();
  });

  it("answers null for a path rendered where it is", () => {
    expect(redirectFor("/automations/script-001?x=1")).toBeNull();
  });
});

describe("a project's tabs (#3558)", () => {
  // PROJECT_TABS is what the project page reads its tab from, so a tab the
  // page shows and this list does not know cannot exist.
  it("knows the address of every tab", () => {
    for (const tab of PROJECT_TABS) expect(isKnownRoute(`/projects/prj_1/${tab}`), tab).toBe(true);
  });

  it("knows the Work board, a work item and an epic", () => {
    expect(isKnownRoute("/projects/prj_1/work")).toBe(true);
    expect(isKnownRoute("/projects/prj_1/work/WEB-12")).toBe(true);
    expect(isKnownRoute("/projects/prj_1/work/WEB-E3")).toBe(true);
  });

  it("knows no other address under a project", () => {
    for (const path of ["/projects/prj_1/works", "/projects/prj_1/work/", "/projects/prj_1/work/WEB-12/history", "/projects/prj_1/team/sam", "/projects/prj_1/overview"]) {
      expect(isKnownRoute(path), path).toBe(false);
    }
  });
});

describe("isCollapsingRoute", () => {
  it("gives a file and a prompt the width of the page", () => {
    for (const path of ["/assets/a-1", "/admin/assets/a-1?tab=versions", "/prompts/p-1#x"]) expect(isCollapsingRoute(path)).toBe(true);
  });

  it("keeps the Admin menu beside every admin page, Settings too (#3620)", () => {
    for (const path of ["/admin/personas", "/admin/keys", "/admin/settings", "/admin/settings/email", "/settings"]) expect(isCollapsingRoute(path)).toBe(false);
  });
});

describe("the addresses of connections and webhooks", () => {
  it("knows a connection, each of its parts and adding one, and nothing else under it", () => {
    for (const path of ["/admin/connections/new", "/admin/connections/api/shop", "/admin/connections/appdb/store-app/health", "/admin/connections/api/a%20b/edit"]) expect(isKnownRoute(path), path).toBe(true);
    for (const path of ["/admin/connections/api", "/admin/connections/api/shop/nonesuch", "/admin/connections/api/shop/edit/more"]) expect(isKnownRoute(path), path).toBe(false);
  });

  it.each([
    ["/admin/connections?kind=api&name=shop", "/admin/connections/api/shop"],
    ["/admin/connections?kind=mcp&name=a%20b&rules=open&type=mcp&q=a", "/admin/connections/mcp/a%20b/enrichment"],
    ["/admin/connections?kind=api&name=shop&signed_in=1#x", "/admin/connections/api/shop?signed_in=1#x"],
    ["/admin/connections?type=api&type=mcp&project=spring&q=shop", "/admin/connections?q=shop&f.kind=api&f.kind=mcp&f.project=spring"],
  ])("sends the old address %s to %s", (old, now) => {
    expect(redirectFor(old)).toBe(now);
    expect(redirectFor(now)).toBeNull();
  });

  it("knows a source, its editor and a new one", () => {
    for (const path of ["/admin/webhooks/new", "/admin/webhooks/new-orders", "/admin/webhooks/new-orders/edit"]) expect(isKnownRoute(path), path).toBe(true);
    expect(isKnownRoute("/admin/webhooks/new-orders/more")).toBe(false);
  });
});

// Where the platform's notifications lead: what notifydelivery, connalert,
// scriptincident, whalert, storagecap, apichange and notifybudget link to.
describe("the link of a notification", () => {
  it("is a page of the shell, or one the server draws", () => {
    for (const at of [
      "/view/2f1c", "/assets/a-1", "/collections/c-1", "/prompts/p-1", "/resources/r-1", "/knowledge/pages/kp-1", "/knowledge/insights/i-1",
      "/approvals", "/approvals/apr-1", "/feedback", "/settings", "/projects/prj_1", "/projects/prj_1/work/WEB-1", "/sites/shop",
      "/automations/s-1", "/automations/s-1/runs/run-1", "/admin/connections", "/admin/connections/api/shop", "/admin/webhooks",
      "/admin/webhooks/orders", "/admin/storage", "/admin/api-catalogs", "/admin/platform-feedback", "/admin/users/ana@example.com",
    ]) expect([at, isKnownRoute(at) || isServedRoute(at) || redirectFor(at) !== null]).toEqual([at, true]);
  });

  it("is loaded in full only where the server draws it", () => {
    for (const at of ["/view/2f1c", "/auth/login", "/notifications/unsubscribe"]) expect([at, isServedRoute(at), isKnownRoute(at)]).toEqual([at, true, false]);
    for (const at of ["/assets/a-1", "/views", "/viewer/1", "/feedback", "/notifications"]) expect([at, isServedRoute(at)]).toEqual([at, false]);
  });
});
