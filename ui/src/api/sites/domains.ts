import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { apiFetch as adminFetch } from "@/api/admin/client";
import { apiFetch } from "@/api/portal/client";
import { listQuery, useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { post, query, siteKey, sitePath, SITES } from "./base";
import type { SiteRequest } from "./site";

// The domains of a site (#3397), and those of every site and application, for
// administrators (#3453).

export type DomainKind = "expired" | "routing_failed" | "private_address" | "other_server" | "no_record" | "not_checked" | "no_certificate" | "expiring" | "ok";

export interface DomainState {
  kind: DomainKind;
  /** Whether people reach the website at the domain now. */
  works: boolean;
  /** Where the name leads. */
  addresses?: string[];
  detail?: string;
  certificate_until?: string;
  days_left?: number;
  checked_at?: string;
  /** Until then another check answers the last one. */
  check_again_at?: string;
  /** When the script that connects domains first said that this one is not ready yet. Left out once it says anything else. */
  waiting_since?: string;
}

/** One line to create at the provider. */
export interface DnsRecord {
  type: "A" | "AAAA" | "CNAME";
  /** Within the zone: "www", or "@" for the zone itself. */
  name: string;
  value: string;
  zone: string;
}

export interface DomainRouting {
  status: "pending" | "ready" | "failed";
  message?: string;
  checked_at?: string;
  /** When the script first said that the domain is not ready yet. */
  pending_since?: string;
  /** That was over an hour ago. */
  overdue?: boolean;
  /** For administrators: the run of the script that connects domains. */
  run_id?: string;
  run_script_id?: string;
}

/** What a domain is, wherever it is shown. */
export interface Domain {
  hostname: string;
  environment?: string;
  primary?: boolean;
  mode?: "serve" | "redirect";
  redirects_to?: string;
  /** Left out for an address that a site has by itself. */
  state?: DomainState;
  records?: DnsRecord[];
  routing?: DomainRouting;
  added_by?: string;
  added_at?: string;
}

export interface OwnDomain extends Domain {
  environment: string;
  state: DomainState;
  public?: boolean;
  /** The wish to make it public, which waits or is approved. */
  request?: SiteRequest;
}

export interface OwnDomains {
  items: OwnDomain[];
  need_attention: number;
  max: number;
  /** false: no administrator saved where domains point. */
  record_known: boolean;
}

export interface AnyDomain extends Domain {
  opens: "site" | "application";
  site?: string;
  application?: string;
  /** endpoints: each endpoint of the application decides. */
  access: "anyone" | "sign_in" | "endpoints";
  redirects_here?: string[];
}

export interface AnyDomains {
  domains: number;
  need_attention: number;
  addresses: number;
  record_known: boolean;
  /** false: a record that leads elsewhere cannot be told from a missing certificate. */
  addresses_known: boolean;
}

export interface FreeCheck {
  hostname: string;
  available: boolean;
  reason?: string;
  records: DnsRecord[];
}

export interface NewDomain {
  hostname: string;
  site?: string;
  application?: string;
  environment?: string;
  /** Makes the environment, after this one. */
  after?: string;
  primary?: boolean;
  mode?: "serve" | "redirect";
  public?: boolean;
  reason?: string;
}

export interface DomainChanged extends Domain {
  status?: "done" | "awaiting_approval";
  undo?: UndoTicket;
}

const domains = (site: string) => [...siteKey(site), "domains"];
const ALL = [...SITES, "all-domains"] as const;
/** While one is being set up, the page looks again by itself. */
const LOOK_AGAIN = 60_000;

const ownPath = (site: string, host: string, rest: string) => sitePath(site, `/domains/${encodeURIComponent(host)}/${rest}`);
const anyPath = (host: string, rest: string) => `/sites/domains/${encodeURIComponent(host)}/${rest}`;
const adminPost = <T>(path: string, body?: unknown) => adminFetch<T>(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) });

export const useOwnDomains = (site: string) =>
  useQuery({
    queryKey: [...domains(site), "list"],
    queryFn: () => apiFetch<OwnDomains>(sitePath(site, "/domains/list")),
    refetchInterval: (q) => (q.state.data?.items.some((d) => !d.state.works) ? LOOK_AGAIN : false),
  });

export const useAnyDomains = (state: ListState, addresses: boolean) =>
  useServerList<AnyDomain, AnyDomains>({ queryKey: [...ALL, addresses ? "addresses" : "domains"], path: `/sites/domains/list${addresses ? "?view=addresses" : ""}`, state, admin: true, people: ["added_by"] });

const MOST = 200;
/** Every row that matches, not only the page that is shown. */
export async function everyMatch(state: ListState, addresses: boolean): Promise<AnyDomain[]> {
  const page = (n: number) => adminFetch<{ items: AnyDomain[]; total: number }>(`/sites/domains/list?${listQuery({ ...state, page: n }, MOST)}${addresses ? "&view=addresses" : ""}`);
  const first = await page(1);
  const rest = await Promise.all(Array.from({ length: Math.ceil(first.total / MOST) - 1 }, (_, i) => page(i + 2)));
  return [first, ...rest].flatMap((p) => p.items);
}

/** One domain of the whole list, for a link that opens it. */
export const useAnyDomain = (host: string | null) =>
  useQuery({
    queryKey: [...ALL, "one", host],
    queryFn: async () => (await adminFetch<{ items: AnyDomain[] }>(`/sites/domains/list${query({ q: host!, per_page: 100 })}`)).items.find((d) => d.hostname === host) ?? null,
    enabled: host !== null,
  });

/** Whether a typed domain can be added. Without a site, an administrator asks for any. */
export const useFreeCheck = (typed: string, site?: string) =>
  useQuery({
    queryKey: [...(site ? domains(site) : ALL), "free", typed],
    queryFn: () => (site ? apiFetch<FreeCheck>(sitePath(site, `/domains/check${query({ hostname: typed })}`)) : adminFetch<FreeCheck>(`/sites/domains/check${query({ hostname: typed })}`)),
    enabled: typed !== "",
    staleTime: 15_000,
    retry: false,
  });

/** What the organization wrote for people who add a domain, filled in for this one. */
export const useOwnInstructions = (site: string, host: string, enabled: boolean) =>
  useQuery({
    queryKey: [...domains(site), "instructions", host],
    queryFn: () => apiFetch<{ dns_instructions?: string }>(sitePath(site, `/dns-instructions${query({ hostname: host })}`)),
    enabled,
    staleTime: 300_000,
  });

/** Reads the domains again wherever they are shown. */
export function useDomainsRefresh(site?: string) {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: ALL });
    if (site) void qc.invalidateQueries({ queryKey: siteKey(site) });
    void qc.invalidateQueries({ queryKey: [...SITES, "list"] });
  };
}

type Looked = { checked?: boolean; next_check_at?: string };

/** Checks a domain, or connects it. Without a site, as an administrator. */
export function useDomainWork(site?: string) {
  const onSettled = useDomainsRefresh(site);
  const check = useMutation({ mutationFn: (host: string) => (site ? post<Looked>(ownPath(site, host, "check")) : adminPost<Looked>(anyPath(host, "check"))), onSettled });
  const connect = useMutation({ mutationFn: (host: string) => (site ? post(sitePath(site, "/routing/retry")) : adminPost(anyPath(host, "connect"))), onSettled });
  return { check, connect };
}

export const useAddDomain = (site?: string) => useMutation({ mutationFn: ({ site: other, ...d }: NewDomain) => (site ? post<DomainChanged>(sitePath(site, "/domains/add"), d) : adminPost<DomainChanged>("/sites/domains/add", { site: other, ...d })) });
export const useChangeDomain = (site: string) => useMutation({ mutationFn: ({ host, ...change }: { host: string; public?: boolean; primary?: boolean; mode?: "serve" | "redirect"; reason?: string }) => post<DomainChanged>(ownPath(site, host, "change"), change) });
export const useMoveDomain = (site: string) => useMutation({ mutationFn: ({ host, environment }: { host: string; environment: string }) => post<DomainChanged>(ownPath(site, host, "move"), { environment }) });
export const useRemoveDomain = (site?: string) => useMutation({ mutationFn: (host: string) => (site ? post<{ undo?: UndoTicket }>(ownPath(site, host, "remove")) : adminPost<{ undo?: UndoTicket }>(anyPath(host, "remove"))) });
