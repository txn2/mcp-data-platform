import { http, HttpResponse } from "msw";
import type { BranchChange, BranchCheck, BranchCopyBody, Site, SiteBranch, SiteBranchSummary } from "@/api/portal/hooks/sites";

// The mocks of a site's branches (#2893): marketing has one open, one released
// and one closed. They change the sites the Sites mock holds, so a branch
// started, released or closed is what the pages read back.

const base = "/api/v1/portal/sites";
const at = "2026-10-14T16:00:00Z";

/** What an open branch lacks, until redirects are added. */
let redirected: string[] = [];
let gone: string[] = [];
/** The original's changes copied into a branch (#3083). */
let copied: string[] = [];

export function resetSiteBranches() {
  redirected = [];
  gone = [];
  copied = [];
}

const branchOf = (b: Partial<SiteBranch>): SiteBranch => ({
  original_id: "site_marketing", original: "marketing", started_from: "prod", start_release: 9, status: "open", created_by: "ana.lopez@example.com", created_at: at, ...b,
});

/** The branches the mock deployment starts with, by name. */
export const BRANCHES: Record<string, { description: string; owner: string; release: number; branch: SiteBranch }> = {
  "marketing-2026": { description: "Redesign for next year", owner: "ana.lopez@example.com", release: 4, branch: branchOf({}) },
  "holiday-pages": {
    description: "Holiday campaign", owner: "sam.lee@example.com", release: 6,
    branch: branchOf({ start_release: 3, status: "released", released: 6, original_release: 5, created_by: "sam.lee@example.com", ended_by: "sam.lee@example.com", ended_at: "2026-11-02T09:00:00Z" }),
  },
  "nav-experiment": {
    description: "", owner: "sam.lee@example.com", release: 1,
    branch: branchOf({ started_from: "dev", start_release: 7, status: "closed", created_by: "sam.lee@example.com", ended_by: "sam.lee@example.com", ended_at: "2026-10-30T09:00:00Z" }),
  },
};

const CHANGES: BranchChange[] = [
  { path: "about.html", there: "changed", here: "changed" },
  { path: "css/site.css", there: "changed", here: "unchanged" },
  { path: "press/index.html", there: "added", here: "missing" },
];

function checkOf(s: Site): BranchCheck {
  const missing = [
    { page: "/blog/2025-launch/", redirect_to: "" },
    { page: "/team/", redirect_to: "/about/team/" },
  ].filter((m) => !redirected.includes(m.page));
  return {
    branch: s.name, branch_release: s.environments.find((e) => e.name === "dev")?.release ?? 0, original: s.branch!.original, start_release: 9, original_release: 12,
    original_environment: "prod", started_at: at,
    changes: CHANGES.map((c) => (copied.includes(c.path) ? { ...c, here: "same" } : c)),
    changes_total: 3,
    missing_pages: missing.map((m) => ({ ...m, left_gone: gone.includes(m.page) })),
    missing_total: missing.length,
  };
}

const refuse = (status: number, detail: string) => HttpResponse.json({ detail }, { status });

export function siteBranchHandlers(find: (name: string) => Site | undefined, all: () => Site[], create: (name: string, description: string) => Site) {
  const dev = (s: Site) => s.environments.find((e) => e.name === "dev")!;
  return [
    http.get(`${base}/:site/branches`, ({ params }) => {
      const branches: SiteBranchSummary[] = all()
        .filter((s) => s.branch?.original === params.site)
        .map((s) => ({ ...s.branch!, name: s.name, description: s.description, owner_email: s.owner_email, releases: Math.max(0, dev(s).release - (s.branch!.started_from === "empty" ? 0 : 1)) }));
      return HttpResponse.json({ branches });
    }),
    http.post(`${base}/:site/branches`, async ({ params, request }) => {
      const b = (await request.json()) as { name: string; description: string; from: SiteBranch["started_from"] };
      const original = find(params.site as string);
      if (!original?.permissions.manage) return refuse(403, `Starting a branch of ${params.site} needs manage access to it. Ask its owner, ${original?.owner_email}.`);
      if (find(b.name)) return refuse(409, "a site with that name exists");
      const s = create(b.name, b.description);
      const start = original.environments.find((e) => e.name === b.from)?.release ?? 0;
      s.branch = branchOf({ original_id: original.id, original: original.name, started_from: b.from, start_release: start, created_by: s.owner_email });
      dev(s).release = b.from === "empty" ? 0 : 1;
      const left = b.description.includes("private folder") ? ["/private/"] : [];
      return HttpResponse.json({ ...s, release: dev(s).release, address: "", folders_left_out: left }, { status: 201 });
    }),
    http.get(`${base}/:site/branch/check`, ({ params }) => {
      const s = find(params.site as string);
      if (!s?.branch) return refuse(422, `${params.site} is not a branch of another site`);
      return HttpResponse.json(checkOf(s));
    }),
    http.post(`${base}/:site/branch/copy`, async ({ params, request }) => {
      const b = (await request.json()) as BranchCopyBody;
      const s = find(params.site as string)!;
      const open = CHANGES.filter((c) => !copied.includes(c.path));
      const asked = b.all_unchanged ? open.filter((c) => c.here !== "changed") : open.filter((c) => b.paths?.includes(c.path));
      const both = asked.find((c) => c.here === "changed" && !b.replace);
      if (both) return refuse(422, `${both.path} was changed in this branch too: send replace true to replace it with ${s.branch!.original}'s`);
      if (asked.length === 0) return refuse(422, `nothing to copy: each file is already the same in this branch as on ${s.branch!.original}`);
      copied = [...copied, ...asked.map((c) => c.path)];
      dev(s).release += 1;
      const paths = asked.map((c) => c.path);
      return HttpResponse.json({ branch: s.name, original: s.branch!.original, original_release: 12, release: dev(s).release, copied: paths, removed: [], address: "" });
    }),
    http.post(`${base}/:site/branch/redirects`, async ({ params, request }) => {
      const b = (await request.json()) as { redirects: { page: string; to: string }[] };
      const bad = b.redirects.find((r) => !r.to.startsWith("/"));
      if (bad) return refuse(422, `the redirect of ${bad.page}: redirect target "${bad.to}" must be a path or an https address`);
      redirected = [...redirected, ...b.redirects.map((r) => r.page)];
      const s = find(params.site as string)!;
      dev(s).release += 1;
      return HttpResponse.json({ release: { number: dev(s).release }, environment: "dev", address: "" });
    }),
    http.put(`${base}/:site/branch/left-gone`, async ({ request }) => {
      const b = (await request.json()) as { page: string; left_gone: boolean };
      gone = gone.filter((p) => p !== b.page);
      if (b.left_gone) gone.push(b.page);
      return new HttpResponse(null, { status: 204 });
    }),
    http.post(`${base}/:site/branch/release`, async ({ params, request }) => {
      const b = (await request.json()) as { release: number; note: string };
      const s = find(params.site as string)!;
      if (b.note === "refuse") return refuse(422, `${s.name} was released into ${s.branch!.original} as release 13, so it is read-only`);
      Object.assign(s.branch!, { status: "released", released: b.release, original_release: 13, ended_by: "admin@example.com", ended_at: "2026-12-18T10:00:00Z" });
      return HttpResponse.json({ branch: s.name, branch_release: b.release, original: s.branch!.original, release: 13, environment: "dev", address: "", status: "released" });
    }),
    http.post(`${base}/:site/branch/close`, ({ params }) => {
      const s = find(params.site as string)!;
      Object.assign(s.branch!, { status: "closed", ended_by: "admin@example.com", ended_at: "2026-12-18T10:00:00Z" });
      return HttpResponse.json({ branch: s.name, original: s.branch!.original, status: "closed" });
    }),
  ];
}
