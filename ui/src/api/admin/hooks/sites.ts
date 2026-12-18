import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw, ApiError } from "../client";
import type { Certificate, DNSGuide } from "@/api/portal/hooks/siteDomainTypes";

// The administrators' side of Sites (#2559): every site address and domain on
// the deployment, which a system administrator adds ingress rules for, and the
// settings section.

export interface DeploymentAddress {
  hostname: string;
  kind: "site_address" | "domain" | "application";
  site?: string;
  environment?: string;
  application?: string;
  /** A site domain's role (#2687): its environment's primary, or a redirect to it. */
  primary?: boolean;
  mode?: "serve" | "redirect";
  redirects_to?: string;
  created_by: string;
  created_at: string;
  /** The certificate a domain last served (#3114); absent until its first check. */
  certificate?: Certificate;
}

export interface DeploymentAddresses {
  addresses: DeploymentAddress[];
  /** Which DNS record a domain needs, in Markdown (#3045); absent when none is saved. */
  dns_instructions?: string;
  /** The instructions filled in for each domain whose certificate is not issued yet (#3136). */
  domain_dns?: Record<string, DNSGuide>;
  /** The Domain addresses saved (#3137); [] when none are. */
  domain_addresses?: string[];
}

export interface SiteSettings {
  pages_domain: string;
  /** Which DNS record a domain needs, in Markdown, at most 4,000 characters (#3045); "" clears it. */
  dns_instructions?: string;
  max_release_files: number;
  max_file_bytes: number;
  max_release_bytes: number;
  crawl_max_pages: number;
  crawl_max_bytes: number;
  /** How many releases an environment with no limit of its own keeps (#2602); 0 keeps every release. */
  releases_keep?: number;
  /** What the daily cleanup does: "delete", or "report", which deletes nothing. */
  releases_mode?: "delete" | "report";
  /** Whether the platform records each site's traffic (#2647). */
  traffic_enabled?: boolean;
  /** How long minute rows are kept, in hours, and hour rows, in days. */
  traffic_minute_hours?: number;
  traffic_hour_days?: number;
  /** The private ranges an application's own identity provider may be on (#2878). */
  identity_private_cidrs?: string[];
  /** The IPv4 and IPv6 addresses site domains point at (#3137); [] clears them. */
  domain_addresses?: string[];
  updated_by?: string;
  updated_at?: string;
}

/** One cleanup (#2602): counts only. */
export interface SiteSweep {
  mode: "delete" | "report";
  run_by?: string;
  scope?: string;
  sites_swept: number;
  releases: number;
  rewritten: number;
  files: number;
  bytes: number;
  orphans: number;
  orphan_bytes: number;
  skipped: number;
  refused: number;
  failed: number;
  started_at: string;
  finished_at: string;
}

export interface SiteRetention {
  keep_default: number;
  mode: "delete" | "report";
  orphan_grace: string;
  every: string;
  sweeps: SiteSweep[];
}

const ADDRESSES = ["admin", "sites", "addresses"] as const;
const SETTINGS = ["admin", "sites", "settings"] as const;

export function useDeploymentAddresses() {
  return useQuery({
    queryKey: ADDRESSES,
    queryFn: () => apiFetch<DeploymentAddresses>("/sites/domains"),
  });
}

export function useAddDeploymentDomain() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: { hostname: string; site?: string; environment?: string; application?: string }) =>
      apiFetch("/sites/domains", { method: "POST", body: JSON.stringify(b) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ADDRESSES }),
  });
}

export function useRemoveDeploymentDomain() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (hostname: string) => {
      const res = await apiFetchRaw(`/sites/domains/${encodeURIComponent(hostname)}`, { method: "DELETE" });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        throw new ApiError(res.status, body.detail ?? res.statusText);
      }
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ADDRESSES }),
  });
}

export function useSiteSettings() {
  return useQuery({ queryKey: SETTINGS, queryFn: () => apiFetch<SiteSettings>("/settings/sites") });
}

export function useSaveSiteSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: SiteSettings) => apiFetch<SiteSettings>("/settings/sites", { method: "PUT", body: JSON.stringify(b) }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["admin", "sites", "retention"] });
      void qc.invalidateQueries({ queryKey: ADDRESSES });
      void qc.invalidateQueries({ queryKey: ["sites"] });
      return qc.invalidateQueries({ queryKey: SETTINGS });
    },
  });
}

/** Release retention as it stands: the default, the mode and the recent cleanups. */
export function useSiteRetention() {
  return useQuery({
    queryKey: ["admin", "sites", "retention"],
    queryFn: () => apiFetch<SiteRetention>("/sites/retention"),
  });
}

/** What DNS instructions are filled in for a hostname (#3136): the saved text, or the text and addresses given before a save. */
export interface DNSPreviewBody {
  hostname: string;
  text?: string;
  domain_addresses?: string[];
}

export function useDNSPreview(body: DNSPreviewBody, enabled = true) {
  return useQuery({
    queryKey: ["admin", "sites", "dns-preview", body],
    queryFn: () => apiFetch<DNSGuide>("/sites/dns-instructions", { method: "POST", body: JSON.stringify(body) }),
    enabled,
    placeholderData: (prev) => prev,
    staleTime: 30_000,
  });
}
