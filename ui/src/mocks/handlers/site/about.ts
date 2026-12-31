import { HttpResponse } from "msw";

import type { EnvironmentFacts, Site, SiteEnvironment, SiteFacts } from "@/api/sites/site";
import type { SiteNote, SiteRow } from "@/api/sites/siteList";
import { changesOf } from "../../data/siteFilesOf";
import { addressOf, canOpen, domainWorks, envOf, findSite, isAdmin, manages, openEnvironments, owns, PAGES, pagesAddress, releaseOf, type MockEnvironment, type MockSite } from "../../data/siteStore";
import { problem } from "../answers";

// What every route of a site shares: who may ask, and the site as it is answered.

export const SITES_BASE = "/api/v1/portal/sites";
export const NOT_THERE = "there is no such site, or it is not shared with you";

type Handle = (site: MockSite, request: Request, params: Record<string, string>) => Response | Promise<Response>;

/** Finds the site of the address, and refuses who may not do it. */
export const forSite = (who: "open" | "manage" | "own", handle: Handle) => async ({ params, request }: { params: Record<string, unknown>; request: Request }) => {
  const site = findSite(params.site);
  if (!site || !canOpen(site)) return problem(404, NOT_THERE);
  if (who === "manage" && !manages(site)) return problem(403, "Only people who manage the site can do this.");
  if (who === "own" && !owns(site)) return problem(403, "Only the owner of the site and administrators can do this.");
  return handle(site, request, params as Record<string, string>);
};

/** A change of files is made on the release of dev the person saw. */
export function changedSince(site: MockSite, base: number | undefined) {
  const dev = site.environments[0]!;
  if (base === undefined || base === dev.release) return undefined;
  const now = releaseOf(site, dev.release);
  return problem(409, `It changed since you opened it: ${now?.by ?? dev.changedBy} changed it.`, { type: "urn:mcp-data-platform:problem:changed-since", changed_by: now?.by ?? dev.changedBy, changed_at: now?.at ?? dev.changedAt });
}

export const search = (request: Request) => new URL(request.url).searchParams;
export const done = () => new HttpResponse(null, { status: 204 });

/** The folders an environment serves, its own in place of the site's. */
export const foldersOf = (s: MockSite, e: MockEnvironment) =>
  s.folders.map((f) => {
    const own = e.own.find((o) => o.prefix === f.prefix);
    const { prefix, scope, scope_id, folder, content } = own ?? f;
    return { prefix, scope, scope_id, folder, content, own: own !== undefined };
  });

const environmentView = (s: MockSite, e: MockEnvironment): SiteEnvironment => ({
  name: e.name, release: e.release, requires_approval: e.requiresApproval, who_may_release: e.mayRelease, public_domains: s.domains.filter((d) => d.environment === e.name && d.public && d.mode !== "redirect").map((d) => d.hostname),
  internal_view: e.internal, access: e.access, keep_releases: e.keep, keep_releases_default: e.keepDefault, releases_kept: Math.min(e.keep || e.release, e.release), folders: manages(s) ? foldersOf(s, e) : undefined, shared_cache_seconds: e.cache,
  status: e.status, message: e.message, back_at: e.backAt, redirect_to: e.redirectTo, keep_path: e.keepPath, status_changed_by: e.changedBy, status_changed_at: e.changedAt,
  tile_failure: e.drawFailure, tile_drawn_at: e.drawnAt, tile_asked: e.drawAsked, promote_warning: manages(s) ? e.behind : undefined,
  application: s.applications.filter((a) => a.environments.includes(e.name)).map(({ id, name }) => ({ id, name }))[0],
});

export function siteView(s: MockSite): Site {
  const envs = openEnvironments(s);
  const own = (f: (env: string) => string) => Object.fromEntries(envs.map((e) => [e.name, f(e.name)]));
  const main = s.main && envs.some((e) => e.name === s.main) ? addressOf(s, s.main) : "";
  return {
    id: s.id, name: s.name, description: s.description, owner_email: s.owner, main_environment: s.main, environments: envs.map((e) => environmentView(s, e)), created_by: s.createdBy, created_at: s.createdAt, address: main,
    more_domains: Math.max(0, s.domains.filter((d) => d.environment === s.main).length - 1), addresses: own((e) => addressOf(s, e)), pages_addresses: own((e) => pagesAddress(s, e)),
    address_note: s.name.length === 2 ? `Names with two characters cannot have an address for each environment. Give each environment people use a domain.` : undefined,
    domains: s.domains.filter((d) => envs.some((e) => e.name === d.environment)).map(({ hostname, environment, public: open, primary, mode, redirects_to }) => ({ hostname, environment, public: open, primary, mode, redirects_to })),
    permissions: { manage: manages(s), own: owns(s), delete: isAdmin() }, environment_name_room: 63 - s.name.length - 2, applications: s.applications, branch: s.branch,
  };
}

const people = (s: MockSite, env: string) => s.grants.filter((g) => g.environments.includes(env));

function factsOf(s: MockSite, e: MockEnvironment): EnvironmentFacts {
  const open = openEnvironments(s);
  const release = releaseOf(s, e.release);
  const before = open[open.indexOf(e) - 1];
  const ahead = before && before.release > e.release ? releaseOf(s, before.release) : undefined;
  const inEnv = people(s, e.name);
  return {
    name: e.name, version: String(e.version), changed_by: e.changedBy, changed_at: release && e.version === 1 ? release.at : e.changedAt,
    release: release && { number: release.number, note: release.note, created_by: release.by, created_at: release.at, files: Object.keys(release.files).length },
    behind: ahead && before && { of: before.name, releases: before.release - e.release, files: changesOf(release?.files ?? {}, ahead.files).length },
    openers: manages(s) ? { people: 1 + inEnv.filter((g) => g.kind === "person").length, teams: inEnv.filter((g) => g.kind === "team").length, personas: inEnv.filter((g) => g.kind === "persona").length } : undefined,
  };
}

export const siteFacts = (s: MockSite): SiteFacts => ({
  version: String(s.version), environments: openEnvironments(s).map((e) => factsOf(s, e)), max_environments: 10, releases: s.releases.length, ...(manages(s) && { internal_people: 212 }),
});

const environmentNote = (e: MockEnvironment): SiteNote[] => (e.status === "online" ? [] : [{ kind: e.status, environment: e.name }]);

/** What is different about a site, the most serious first. */
export function notesOf(s: MockSite): SiteNote[] {
  const open = openEnvironments(s);
  const [dev, prod] = [open[0], open[open.length - 1]];
  const works = s.domains.filter((d) => !domainWorks(d)).map((): SiteNote => ({ kind: "domain" })).slice(0, 1);
  const states = [...open].sort((a, b) => a.status.localeCompare(b.status)).flatMap(environmentNote);
  return [...works, ...states, ...stage(s, dev, prod)];
}

function stage(s: MockSite, dev?: MockEnvironment, prod?: MockEnvironment): SiteNote[] {
  if (!s.environments.some((e) => e.release)) return [{ kind: "new" }];
  if (s.branch) return [{ kind: "branch", of: s.branch.original }];
  if (!dev || !prod) return [];
  if (!prod.release) return [{ kind: "not_live", environment: prod.name }];
  return prod.status === "online" && dev.release > prod.release ? [{ kind: "behind", environment: prod.name, behind: dev.release - prod.release }] : [];
}

export function rowOf(s: MockSite): SiteRow {
  const envs = openEnvironments(s);
  const main = envOf(s, s.main);
  const shown = main && main.release > 0 ? main : [...envs].reverse().find((e) => e.release > 0);
  const drawn = shown?.status === "online" ? shown.name : "";
  return {
    id: s.id, name: s.name, description: s.description, owner_email: s.owner, created_at: s.createdAt, status: notesOf(s), address: main?.release ? addressOf(s, main.name) : "",
    own_addresses: s.domains.map((d) => d.hostname),
    more_addresses: Math.max(0, s.domains.filter((d) => d.environment === s.main).length - 1), open_to: s.domains.some((d) => d.public) ? "anyone" : "people", requests_24h: s.requests24h,
    environments: envs.map(({ name, release, status }) => ({ name, release, status })), picture_of: drawn, projects: s.projects, attributes: s.attributes, manage: manages(s), own: owns(s), delete: isAdmin(),
  };
}

/** The address a name gives a site, and why it cannot be used. */
export function nameFrom(input: string): { name: string; refusal?: string } {
  const name = input.toLowerCase().replace(/[\s_./:+]+/g, "-").replace(/[^a-z0-9-]/g, "").replace(/-+/g, "-").replace(/^-|-$/g, "");
  if (!name) return { name, refusal: "Type at least one letter from a to z." };
  if (!/^[a-z]/.test(name)) return { name, refusal: "Start with a letter." };
  if (name.length === 2) return { name, refusal: "A name cannot have two characters. Use one, or three and more." };
  if (name.length > 57) return { name, refusal: `This name has ${name.length} characters in the address. Up to 57 are possible.` };
  return findSite(name) ? { name, refusal: "A site with this name exists. Choose another name." } : { name };
}
export const addressesFor = (name: string) => ({ dev: `https://${name}--dev.${PAGES}`, prod: `https://${name}.${PAGES}` });
