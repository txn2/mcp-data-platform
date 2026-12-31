import { http, HttpResponse } from "msw";

import type { AnyDomain, DnsRecord, DomainRouting, DomainState, NewDomain, OwnDomain } from "@/api/sites/domains";
import { ago, domain, EDGE, envOf, environment, event, findSite, isAdmin, ME, nextId, owns, PAGES, pagesAddress, PRIYA, remember, resetSites, sites, type DomainKind, type MockDomain, type MockSite } from "../../data/siteStore";
import { mockDirectoryUsers } from "../../data/users";
import { mockList, type MockList } from "../../serverList";
import { problem } from "../answers";
import { mockUndo } from "../shared";
import { dns, fillDNS } from "../siteDNS";
import { forSite, search, SITES_BASE } from "./about";

// The domains of a site (#3397), and of every site and application, for
// administrators (#3453). `mock-domains` in the browser's storage shows an
// installation without the settings: "no-record", "no-addresses", "fine".

const ADMIN = "/api/v1/admin/sites/domains";
const mode = () => globalThis.localStorage?.getItem("mock-domains") ?? "";
const MOST = 50;
const PUBLIC_ADDRESS = "203.0.113.10";

/** The domains of the example application, which belong to no site. */
let own: (MockDomain & { application: string })[] = [];
const seed = () => [
  { ...domain("orders.example.com", "", "ok", { addedBy: PRIYA, primary: false }), application: "order-system" },
  { ...domain("api.example.com", "", "no_certificate", { addedBy: ME, addedAt: ago(95) }), application: "order-system" },
];
own = seed();
/** The domains of applications, for a test. */
export const applicationDomains = () => own;
export const resetDomains = () => { own = seed(); resetSites(); };

export function recordsOf(host: string): DnsRecord[] {
  if (mode() === "no-record") return [];
  const zone = host.split(".").slice(-2).join(".");
  return host === zone ? [{ type: "A", name: "@", value: PUBLIC_ADDRESS, zone }] : [{ type: "CNAME", name: host.slice(0, -zone.length - 1), value: EDGE, zone }];
}

const LEADS: Partial<Record<DomainKind, string[]>> = { private_address: ["10.0.4.12"], other_server: ["198.51.100.24"], no_record: [], not_checked: [] };
const DETAIL: Partial<Record<DomainKind, string>> = { no_certificate: "The certificate is for *.example.net and does not cover this domain. It was issued by Example CA.", routing_failed: "The server answered “403 Forbidden”.", expired: "The certificate expired." };
const MINUTE = 60_000;

const kindOf = (d: MockDomain): DomainKind => (mode() === "fine" ? "ok" : mode() === "no-addresses" && d.kind === "other_server" ? "no_certificate" : d.kind);

function stateOf(d: MockDomain): DomainState {
  const kind = kindOf(d);
  const left = kind === "expired" ? -2 : ["ok", "expiring"].includes(kind) ? d.daysLeft : undefined;
  const checked = kind === "not_checked" ? undefined : d.checkedAt;
  const again = d.askedAt === undefined ? 0 : d.askedAt + MINUTE;
  return {
    kind, works: ["ok", "expiring"].includes(kind), addresses: LEADS[kind] ?? [PUBLIC_ADDRESS], detail: DETAIL[kind], checked_at: checked, days_left: left,
    certificate_until: left === undefined ? undefined : new Date(Date.now() + left * 24 * 60 * MINUTE).toISOString(),
    check_again_at: again > Date.now() ? new Date(again).toISOString() : undefined, waiting_since: d.waitingSince,
  };
}

const routingOf = (d: MockDomain): DomainRouting | undefined => {
  if (d.waitingSince) return { status: "pending", message: "Waiting for the certificate", pending_since: d.waitingSince, overdue: d.kind === "routing_failed" };
  if (d.kind === "routing_failed") return { status: "failed", message: DETAIL.routing_failed, ...(isAdmin() && { run_id: "run-042", run_script_id: "script-001" }) };
  return d.connecting ? { status: "pending" } : undefined;
};

const common = (d: MockDomain) => ({
  hostname: d.hostname, environment: d.environment, primary: d.primary ?? false, mode: d.mode, redirects_to: d.redirects_to, state: stateOf(d), records: recordsOf(d.hostname), routing: routingOf(d), added_by: d.addedBy, added_at: d.addedAt,
});
const viewOf = (d: MockDomain): OwnDomain => ({ ...common(d), public: d.public, request: d.request });

/** Whoever redirects follows the main domain of the environment, and serves the site itself where there is none. */
function settle(s: MockSite) {
  s.domains.forEach((d) => {
    const main = s.domains.find((x) => x.primary && x.environment === d.environment);
    if (d.mode !== "redirect") return;
    if (!main) Object.assign(d, { mode: "serve", redirects_to: undefined });
    else Object.assign(d, { redirects_to: main.hostname, public: main.public });
  });
}

const tell = (s: MockSite, action: string, d: MockDomain, more: object = {}) => s.events.unshift(event(0, "domains", action, { subject: d.hostname, environments: [d.environment], ...more }));
const answer = (d: MockDomain, undo?: () => void, more: object = {}, status = 200) => HttpResponse.json({ ...viewOf(d), status: "done", ...(undo && { undo: mockUndo(undo) }), ...more }, { status });

const hostOf = (typed: string) => typed.trim().toLowerCase().replace(/^[a-z]+:\/\//, "").replace(/[/?#:].*$/, "").replace(/\.$/, "");
const FULL = /^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$/;

function whyNot(host: string, asked?: MockSite): string {
  if (!FULL.test(host)) return "Type a full domain name, such as stores.example.com.";
  if (host.endsWith(`.${PAGES}`)) return `Addresses that end in ${PAGES} are given out by this portal. Type a domain of your organization.`;
  const s = sites.find((x) => x.domains.some((d) => d.hostname === host));
  if (s && s === asked) return "This site already has this domain.";
  if (s) return isAdmin() ? `The site “${s.name}” of ${s.owner} uses this domain. Remove it there first.` : "This domain is already in use on this portal. Contact an administrator or enter another domain.";
  const app = own.find((d) => d.hostname === host);
  return app ? `The application “${app.application}” uses this domain. Remove it there first.` : "";
}
const checkOf = (typed: string, s?: MockSite) => {
  const hostname = hostOf(typed);
  const reason = whyNot(hostname, s);
  return HttpResponse.json({ hostname, available: !reason, ...(reason && { reason }), records: reason ? [] : recordsOf(hostname) });
};

function wish(s: MockSite, d: MockDomain, reason?: string) {
  const request = { id: nextId("apr"), kind: "public_domain" as const, status: "pending" as const, environment: d.environment, domain: d.hostname, reason, requested_by: ME, requested_at: new Date().toISOString() };
  s.requests.push(request);
  d.request = request;
  return { status: "awaiting_approval", approval: { id: request.id } };
}

function add(s: MockSite, b: NewDomain) {
  const hostname = hostOf(b.hostname);
  const reason = whyNot(hostname, s) || (s.domains.length >= MOST ? `A site can have ${MOST} domains. Remove one first.` : "") || (b.environment === "dev" ? "The dev environment cannot have a domain." : "");
  if (reason) return problem(422, reason);
  if (b.public && !owns(s)) return problem(403, "Only the owner of the site and administrators can make a domain public.");
  const undo = remember(s);
  if (!envOf(s, b.environment)) s.environments.splice(s.environments.findIndex((e) => e.name === b.after) + 1, 0, environment(b.environment!, 0));
  const waits = Boolean(b.public) && envOf(s, b.environment)!.requiresApproval && !isAdmin();
  if (b.primary) s.domains.forEach((d) => { if (d.environment === b.environment) d.primary = false; });
  const made = domain(hostname, b.environment!, "not_checked", { public: Boolean(b.public) && !waits, primary: b.primary ?? false, mode: b.mode ?? "serve", addedAt: new Date().toISOString() });
  s.domains.push(made);
  settle(s);
  tell(s, "domain_added", made);
  return answer(made, undo, waits ? wish(s, made, b.reason) : {}, 201);
}

function remove(s: MockSite, d: MockDomain) {
  if (envOf(s, d.environment)?.requiresApproval && !isAdmin()) return problem(403, `${d.environment} needs approvals, so only an administrator can remove a domain from it.`);
  const undo = remember(s);
  s.domains = s.domains.filter((x) => x !== d);
  settle(s);
  tell(s, "domain_removed", d);
  return HttpResponse.json({ undo: mockUndo(undo) });
}

/** What the next look finds: each check brings a domain one step on. */
const NEXT: Partial<Record<DomainKind, DomainKind>> = { not_checked: "no_record", no_record: "no_certificate", other_server: "no_certificate", private_address: "no_certificate", no_certificate: "ok", expired: "ok" };

function check(d: MockDomain) {
  const held = d.askedAt !== undefined && d.askedAt + MINUTE > Date.now();
  if (!held) Object.assign(d, { askedAt: Date.now(), checkedAt: new Date().toISOString(), kind: NEXT[d.kind] ?? d.kind });
  return HttpResponse.json({ hostname: d.hostname, checked: !held, next_check_at: new Date((d.askedAt ?? 0) + MINUTE).toISOString() });
}
const connect = (d: MockDomain) => Object.assign(d, { kind: "no_certificate", connecting: true });

const forDomain = (handle: (s: MockSite, d: MockDomain, request: Request) => Response | Promise<Response>) =>
  forSite("manage", (s, request, params) => {
    const d = s.domains.find((x) => x.hostname === params.hostname);
    return d ? handle(s, d, request) : problem(404, "This site does not have this domain.");
  });

interface Change { public?: boolean; primary?: boolean; mode?: "serve" | "redirect"; reason?: string }

function change(s: MockSite, d: MockDomain, b: Change) {
  if (b.public && !owns(s)) return problem(403, "Only the owner of the site and administrators can make a domain public.");
  const gated = envOf(s, d.environment)?.requiresApproval && !isAdmin();
  if (b.public && gated) return answer(d, undefined, wish(s, d, b.reason));
  const undo = remember(s);
  if (b.primary) { s.domains.forEach((x) => { if (x.environment === d.environment) x.primary = false; }); Object.assign(d, { primary: true, mode: "serve", redirects_to: undefined }); tell(s, "domain_main", d); }
  if (b.mode) { d.mode = b.mode; if (b.mode === "serve") d.redirects_to = undefined; tell(s, "domain_mode", d, { detail: b.mode }); }
  if (b.public !== undefined) { Object.assign(d, { public: b.public, request: undefined }); tell(s, b.public ? "domain_public" : "domain_sign_in", d); }
  settle(s);
  return answer(d, b.public === false && gated ? undefined : undo);
}

const anyOf = (s: MockSite, d: MockDomain): AnyDomain => ({ ...common(d), opens: "site", site: s.name, access: d.public ? "anyone" : "sign_in", redirects_here: d.primary ? s.domains.filter((x) => x.mode === "redirect" && x.environment === d.environment).map((x) => x.hostname) : [] });
const everyDomain = (): AnyDomain[] => [...sites.flatMap((s) => s.domains.map((d) => anyOf(s, d))), ...own.map((d): AnyDomain => ({ ...common(d), environment: undefined, opens: "application", application: d.application, access: "endpoints", redirects_here: [] }))];
const everyAddress = (): AnyDomain[] => sites.flatMap((s) => {
  const all = [...(s.main ? [{ host: `${s.name}.${PAGES}`, env: s.main }] : []), ...s.environments.map((e) => ({ host: `${s.name}--${e.name}.${PAGES}`, env: e.name }))].filter((a) => pagesAddress(s, a.env));
  return all.map((a) => ({ hostname: a.host, opens: "site", site: s.name, environment: a.env, access: "sign_in", primary: false, redirects_here: [], records: [], added_by: s.owner, added_at: s.createdAt }));
});

const ORDER: DomainKind[] = ["expired", "routing_failed", "private_address", "other_server", "no_record", "not_checked", "no_certificate", "expiring", "ok"];
const nameOf = (email?: string) => mockDirectoryUsers.filter((u) => u.email === email).map((u) => `${u.first_name} ${u.last_name}`)[0] ?? email ?? "";
const by = (f: (d: AnyDomain) => string | number) => (a: AnyDomain, b: AnyDomain) => { const [x, y] = [f(a), f(b)]; return (typeof x === "number" ? x - Number(y) : x.localeCompare(String(y))) || a.hostname.localeCompare(b.hostname); };
const rank = (d: AnyDomain) => (d.state ? ORDER.indexOf(d.state.kind) : 0);
const LIST: MockList<AnyDomain> = {
  text: (d) => [d.hostname, d.site, d.application, d.environment, d.added_by, nameOf(d.added_by), d.state?.kind.replace(/_/g, " ")],
  filters: { status: (d) => [d.state?.kind], opens: (d) => [d.opens], access: (d) => [d.access], added_by: (d) => [d.added_by], environment: (d) => [d.environment], attention: (d) => [d.state && d.state.kind !== "ok" ? "yes" : "no"] },
  times: { added: (d) => d.added_at },
  sorts: { hostname: by((d) => d.hostname), opens: by((d) => d.site ?? d.application ?? ""), status: by(rank), access: by((d) => d.access), certificate: by((d) => d.state?.certificate_until ?? "9"), added_by: by((d) => nameOf(d.added_by)), added: by((d) => d.added_at ?? "") },
  order: by(rank),
};

const known = (host: unknown) => { const s = sites.find((x) => x.domains.some((d) => d.hostname === host)); return { s, d: s?.domains.find((d) => d.hostname === host) ?? own.find((d) => d.hostname === host) }; };
const forAny = (handle: (d: MockDomain, s?: MockSite) => Response) => ({ params }: { params: Record<string, unknown> }) => {
  const { s, d } = known(params.hostname);
  return d ? handle(d, s) : problem(404, "There is no such domain.");
};

async function addAny(request: Request) {
  const b = (await request.json()) as NewDomain;
  if (b.site) { const s = findSite(b.site); return s ? add(s, b) : problem(404, "There is no such site."); }
  const hostname = hostOf(b.hostname);
  const reason = whyNot(hostname);
  if (reason) return problem(422, reason);
  const made = { ...domain(hostname, "", "not_checked", { public: false, addedAt: new Date().toISOString() }), application: b.application! };
  own.unshift(made);
  return answer(made, undefined, {}, 201);
}

export const siteDomainHandlers = [
  http.get(`${SITES_BASE}/:site/domains/list`, forSite("open", (s) => {
    const items = s.domains.map(viewOf);
    return HttpResponse.json({ items, need_attention: items.filter((d) => d.state.kind !== "ok").length, max: MOST, record_known: mode() !== "no-record" });
  })),
  http.get(`${SITES_BASE}/:site/domains/check`, forSite("manage", (s, request) => checkOf(search(request).get("hostname") ?? "", s))),
  http.get(`${SITES_BASE}/:site/dns-instructions`, forSite("manage", (_, request) => HttpResponse.json(fillDNS(dns.text, search(request).get("hostname") ?? "")))),
  http.post(`${SITES_BASE}/:site/domains/add`, forSite("manage", async (s, request) => add(s, (await request.json()) as NewDomain))),
  http.post(`${SITES_BASE}/:site/domains/:hostname/change`, forDomain(async (s, d, request) => change(s, d, (await request.json()) as Change))),
  http.post(`${SITES_BASE}/:site/domains/:hostname/move`, forDomain(async (s, d, request) => {
    const { environment: to } = (await request.json()) as { environment: string };
    const undo = remember(s);
    const from = d.environment;
    Object.assign(d, { environment: to, primary: !s.domains.some((x) => x.primary && x.environment === to) });
    settle(s);
    tell(s, "domain_moved", d, { environments: [from, to] });
    return answer(d, undo);
  })),
  http.post(`${SITES_BASE}/:site/domains/:hostname/remove`, forDomain((s, d) => remove(s, d))),
  http.post(`${SITES_BASE}/:site/domains/:hostname/check`, forDomain((_, d) => check(d))),
  http.post(`${SITES_BASE}/:site/routing/retry`, forSite("manage", (s) => {
    s.domains.filter((d) => d.kind === "routing_failed").forEach(connect);
    return HttpResponse.json({ site: s.name, retried: true }, { status: 202 });
  })),

  http.get(`${ADMIN}/list`, ({ request }) => {
    const [domains, addresses] = [everyDomain(), everyAddress()];
    const counts = { domains: domains.length, need_attention: domains.filter((d) => d.state?.kind !== "ok").length, addresses: addresses.length, record_known: mode() !== "no-record", addresses_known: !["no-record", "no-addresses"].includes(mode()) };
    return mockList(request, search(request).get("view") === "addresses" ? addresses : domains, LIST, counts);
  }),
  http.get(`${ADMIN}/check`, ({ request }) => checkOf(search(request).get("hostname") ?? "")),
  http.post(`${ADMIN}/add`, ({ request }) => addAny(request)),
  http.post(`${ADMIN}/:hostname/check`, forAny((d) => check(d))),
  http.post(`${ADMIN}/:hostname/connect`, forAny((d, s) => { connect(d); return HttpResponse.json({ site: s?.name, retried: true }, { status: 202 }); })),
  http.post(`${ADMIN}/:hostname/remove`, forAny((d, s) => {
    if (s) return remove(s, d);
    const before = own;
    own = own.filter((x) => x !== d);
    return HttpResponse.json({ undo: mockUndo(() => { own = before; }) });
  })),
];

