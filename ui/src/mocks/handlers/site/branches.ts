import { http, HttpResponse } from "msw";

import type { MissingPage, OriginalChange } from "@/api/sites/branches";
import type { SiteBranch } from "@/api/sites/site";
import { mockDirectoryUsers } from "../../data/users";
import { addressOfPage, changesOf, isPage, redirectsOf, type MockFile, withRedirects } from "../../data/siteFilesOf";
import { addSite, addressOf, environment, findSite, makeSite, manages, ME, publish, releaseOf, sites, type MockSite } from "../../data/siteStore";
import { mockList, type MockList } from "../../serverList";
import { problem } from "../answers";
import { forSite, nameFrom, search, SITES_BASE, siteView } from "./about";

// Branches (#3393), and what releasing one would change (#3394).

/** localStorage["mock-sites"] = "left-out" has folders the reader cannot open, "waiting" a release in dev nobody promoted. */
const mode = () => globalThis.localStorage?.getItem("mock-sites");

type Row = SiteBranch & { name: string; description: string; owner_email: string; releases: number; last_release_at?: string };
const nameOf = (email: string) => {
  const u = mockDirectoryUsers.find((d) => d.email === email);
  return u ? `${u.first_name} ${u.last_name}` : email;
};

const LIST: MockList<Row> = {
  text: (r) => [r.name, r.description, r.owner_email, nameOf(r.owner_email)],
  filters: { state: (r) => (r.status === "open" ? ["open"] : ["ended", r.status]), owner: (r) => [r.owner_email] },
  sorts: { name: (a, b) => a.name.localeCompare(b.name), started: (a, b) => a.created_at.localeCompare(b.created_at), owner: (a, b) => nameOf(a.owner_email).localeCompare(nameOf(b.owner_email)) },
  order: (a, b) => b.created_at.localeCompare(a.created_at),
};

const rowOf = (s: MockSite): Row => ({ ...s.branch!, name: s.name, description: s.description, owner_email: s.owner, releases: s.releases.length - (s.branch!.started_from === "empty" ? 0 : 1), last_release_at: s.releases.length > 1 ? s.releases[s.releases.length - 1]!.at : undefined });

const filesNow = (s: MockSite) => releaseOf(s, s.environments[0]!.release)?.files ?? {};
const sha = (files: Record<string, MockFile>, path: string) => files[path]?.sha;
const THERE = { changed: "changed", added: "added", deleted: "removed" } as const;

function holds(was: string | undefined, is: string | undefined, mine: string | undefined): OriginalChange["here"] {
  if (mine === is) return "same";
  if (mine !== was) return "changed";
  if (!mine) return "missing";
  return is ? "unchanged" : "still_here";
}

const similarOf = (page: string, mine: string[]) => {
  const last = page.split("/").filter(Boolean).pop() ?? "";
  return mine.find((p) => p.split("/").filter(Boolean).pop() === last) ?? { prices: "/costs" }[last];
};

function compared(s: MockSite, original: MockSite) {
  const start = releaseOf(original, s.branch!.start_release ?? 0)?.files ?? {};
  const [there, here] = [filesNow(original), filesNow(s)];
  const changes = changesOf(start, there).map((c): OriginalChange => ({ path: c.path, there: THERE[c.change], here: holds(sha(start, c.path), sha(there, c.path), sha(here, c.path)) }));
  const mine = Object.keys(here).filter(isPage).map(addressOfPage);
  const led = new Set([...mine, ...redirectsOf(here).map((r) => r.from.replace(/\.html$/, ""))]);
  const missing = Object.keys(there).filter(isPage).map(addressOfPage).filter((p) => !led.has(p)).map((page): MissingPage => {
    const similar = similarOf(page, mine);
    return { page, redirect_to: similar ?? "/", similar, chosen: s.chosen[page], left_gone: s.leftGone.includes(page) };
  });
  return { changes, missing };
}

function check(s: MockSite) {
  const original = findSite(s.branch!.original_id)!;
  const dev = original.environments[0]!;
  const { changes, missing } = compared(s, original);
  const last = releaseOf(original, dev.release)!;
  const waits = mode() === "waiting" && dev.release !== original.environments[original.environments.length - 1]!.release;
  return HttpResponse.json({
    branch: s.name, branch_release: s.environments[0]!.release, original: original.name, start_release: s.branch!.start_release, original_release: dev.release, original_environment: "dev", started_at: s.branch!.created_at,
    can_release: manages(original), original_owner: original.owner, changes, changes_total: changes.length, missing_pages: missing, missing_total: missing.length,
    ...(waits && { dev_release: dev.release, waiting: { release: dev.release, note: last.note, created_by: last.by, created_at: last.at } }),
  });
}

/** Runs only on an open branch that has files. */
const forBranch = (handle: (s: MockSite, request: Request) => Response | Promise<Response>) => forSite("manage", (s, request) => {
  if (!s.branch) return problem(422, `${s.name} is not a branch.`);
  if (s.branch.status !== "open") return problem(422, "This branch has ended. It can no longer be changed or released.");
  if (!s.environments[0]!.release) return problem(422, `${s.name} has no release yet: publish to it first`);
  return handle(s, request);
});

async function copy(s: MockSite, request: Request) {
  const b = (await request.json()) as { paths: string[]; all_unchanged: boolean; replace: boolean };
  const original = findSite(s.branch!.original_id)!;
  if (!manages(original)) return problem(403, `Only people who manage ${original.name} can copy its files.`);
  const open = compared(s, original).changes.filter((c) => c.here !== "same");
  const wanted = b.all_unchanged ? open.filter((c) => c.here !== "changed") : open.filter((c) => b.paths.includes(c.path));
  if (!b.replace && wanted.some((c) => c.here === "changed")) return problem(422, "This file changed in the branch too. Compare the two first.");
  const there = filesNow(original);
  const files = { ...filesNow(s) };
  for (const { path } of wanted) {
    if (there[path]) files[path] = there[path];
    else delete files[path];
  }
  const paths = wanted.map((c) => c.path);
  const made = publish(s, files, `Copied ${paths.length} files from ${original.name}`);
  return HttpResponse.json({ copied: paths.filter((p) => there[p]), removed: paths.filter((p) => !there[p]), release: made.number });
}

export const siteBranchHandlers = [
  http.get(`${SITES_BASE}/:site/branches/list`, forSite("manage", (s, request) => mockList(request, sites.filter((x) => x.branch?.original_id === s.id).map(rowOf), LIST))),
  http.get(`${SITES_BASE}/:site/branches/plan`, forSite("manage", (s, request) => {
    const from = search(request).get("from") ?? "prod";
    const release = s.environments.find((e) => e.name === from)?.release;
    if (!release) return problem(422, `${from} has no release yet.`);
    return HttpResponse.json({ from, release, left_out: mode() === "left-out" ? [{ prefix: "/photos/", added_by: "priya@example.com" }, { prefix: "/news/", added_by: "priya@example.com" }] : [] });
  })),
  http.post(`${SITES_BASE}/:site/branches`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { name: string; description: string; from: "prod" | "dev" | "empty" };
    const { name, refusal } = nameFrom(b.name);
    if (refusal) return problem(422, refusal);
    const start = s.environments.find((e) => e.name === b.from)?.release ?? 0;
    const at = new Date().toISOString();
    const made = makeSite({
      name, description: b.description, envs: [environment("dev", start ? 1 : 0), environment("prod", 0)], createdAt: at,
      releases: start ? [{ number: 1, files: releaseOf(s, start)!.files, note: `Started from ${b.from} of ${s.name}`, by: ME, at, origin: { kind: "site", name: s.name, release: start } }] : [],
      branch: { original_id: s.id, original: s.name, started_from: b.from, start_release: start, status: "open", created_by: ME, created_at: at },
    });
    addSite(made);
    return HttpResponse.json({ ...siteView(made), release: start ? 1 : 0, address: addressOf(made, "dev"), folders_left_out: [] }, { status: 201 });
  })),
  http.get(`${SITES_BASE}/:site/branch/check`, forBranch(check)),
  http.post(`${SITES_BASE}/:site/branch/copy`, forBranch(copy)),
  http.put(`${SITES_BASE}/:site/branch/redirects/chosen`, forBranch(async (s, request) => {
    const { redirects } = (await request.json()) as { redirects: { page: string; to: string }[] };
    for (const { page, to } of redirects) {
      if (to) s.chosen[page] = to;
      else delete s.chosen[page];
      s.leftGone = s.leftGone.filter((p) => p !== page);
    }
    return check(s);
  })),
  http.put(`${SITES_BASE}/:site/branch/left-gone`, forBranch(async (s, request) => {
    const { page, left_gone } = (await request.json()) as { page: string; left_gone: boolean };
    s.leftGone = s.leftGone.filter((p) => p !== page);
    if (left_gone) { s.leftGone.push(page); delete s.chosen[page]; }
    return check(s);
  })),
  http.post(`${SITES_BASE}/:site/branch/release`, forBranch(async (s, request) => {
    const b = (await request.json()) as { release: number; note: string };
    const original = findSite(s.branch!.original_id)!;
    if (!manages(original)) return problem(403, `Only people who manage ${original.name} can release this branch.`);
    const from = b.release || s.environments[0]!.release;
    const files = withRedirects(releaseOf(s, from)!.files, Object.entries(s.chosen).map(([page, to]) => ({ from: page, to })));
    const made = publish(original, files, b.note || `Release of the branch ${s.name}`, { origin: { kind: "branch", name: s.name, release: from } });
    Object.assign(s.branch!, { status: "released", released: made.number, ended_by: ME, ended_at: made.at });
    return HttpResponse.json({ branch: s.name, branch_release: from, original: original.name, release: made.number, environment: "dev", address: addressOf(original, "dev"), status: "released" });
  })),
];
