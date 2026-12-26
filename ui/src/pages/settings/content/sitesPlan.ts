import type { KeepPreview } from "@/api/admin/hooks/siteChecks";
import { formatBytes } from "@/lib/format";
import type { Risk } from "@/lib/settings";
import { plural, sayCount } from "@/lib/values";
import type { SectionPlan } from "../section/meet";
import { DAY, HOUR, none, sayTime, some } from "../section/say";

// Where sites live, how large they may be and how long their releases are
// kept (#3517).

interface Settings {
  pages_domain?: string;
  domain_target?: string;
  domain_addresses?: string[] | null;
  dns_instructions?: string;
  max_release_files?: number;
  max_file_bytes?: number;
  max_release_bytes?: number;
  crawl_max_pages?: number;
  crawl_max_bytes?: number;
  releases_keep?: number;
  releases_mode?: string;
  traffic_enabled?: boolean;
  traffic_minute_hours?: number;
  traffic_hour_days?: number;
  identity_private_cidrs?: string[] | null;
}

export type Cleanup = "delete" | "report";

export interface SitesForm {
  pages_domain: string;
  domain_target: string;
  domain_addresses: string[];
  dns_instructions: string;
  max_release_files: number | null;
  max_file_bytes: number | null;
  max_release_bytes: number | null;
  crawl_max_pages: number | null;
  /** Every release is kept. */
  all: boolean;
  releases_keep: number | null;
  releases_mode: Cleanup;
  traffic_enabled: boolean;
  /** In seconds. */
  traffic_minute_hours: number | null;
  traffic_hour_days: number | null;
  identity_private_cidrs: string[];
  /** It has no field here, and is sent back as it is: 0 would reset it. */
  crawl_max_bytes: number;
}

export interface SitesFacts {
  sites: number;
  applications: number;
  largest_files: number;
  largest_bytes: number;
  last_cleanup?: { at: string; mode: Cleanup; releases: number; bytes: number; failed: number };
}

const USUAL_KEPT = 50;
const saySize = (n: number | null) => (n === null ? "empty" : formatBytes(n));
const sayNumber = (n: number | null) => (n === null ? "empty" : sayCount(n));
const sayList = (list: string[]) => list.join(", ") || "none";

export const CLEANUP: Record<Cleanup, { label: string; help: string }> = {
  delete: { label: "Delete older releases and their files", help: "This cannot be undone." },
  report: { label: "Only report what would be deleted", help: "Nothing is deleted." },
};

export const SITES_PLAN: SectionPlan<Settings, SitesForm, SitesFacts> = {
  id: "sites",
  path: "/settings/sites",
  fields: [
    { id: "pages_domain", label: "Pages domain", noUsual: true },
    { id: "domain_target", label: "CNAME target for custom domains" },
    { id: "domain_addresses", label: "IP addresses for custom domains", say: sayList },
    { id: "dns_instructions", label: "Custom domain instructions", say: (text: string) => (text ? plural([...text].length, "character") : "none") },
    { id: "max_release_files", label: "Files per release", say: sayNumber },
    { id: "max_file_bytes", label: "Largest file", say: saySize },
    { id: "max_release_bytes", label: "Release size", say: saySize },
    { id: "crawl_max_pages", label: "Pages per website copy", say: sayNumber },
    { id: "all", label: "Keep releases", from: "releases_keep", say: (all: boolean) => (all ? "all releases" : "only the newest") },
    { id: "releases_keep", label: "Number of releases to keep", say: sayNumber },
    { id: "releases_mode", label: "Daily cleanup", say: (m: Cleanup) => CLEANUP[m].label },
    { id: "traffic_enabled", label: "Collect traffic statistics" },
    { id: "traffic_minute_hours", label: "Keep per-minute data for", say: (n: number | null) => sayTime(n) },
    { id: "traffic_hour_days", label: "Keep per-hour data for", say: (n: number | null) => sayTime(n) },
    { id: "identity_private_cidrs", label: "Allowed private address ranges", say: sayList },
  ],
  read: (s) => ({
    pages_domain: s.pages_domain ?? "",
    domain_target: s.domain_target ?? "",
    domain_addresses: s.domain_addresses ?? [],
    dns_instructions: s.dns_instructions ?? "",
    max_release_files: some(s.max_release_files),
    max_file_bytes: some(s.max_file_bytes),
    max_release_bytes: some(s.max_release_bytes),
    crawl_max_pages: some(s.crawl_max_pages),
    all: s.releases_keep === 0,
    releases_keep: some(s.releases_keep) ?? USUAL_KEPT,
    releases_mode: s.releases_mode === "report" ? "report" : "delete",
    traffic_enabled: s.traffic_enabled ?? true,
    traffic_minute_hours: some(s.traffic_minute_hours, HOUR),
    traffic_hour_days: some(s.traffic_hour_days, DAY),
    identity_private_cidrs: s.identity_private_cidrs ?? [],
    crawl_max_bytes: s.crawl_max_bytes ?? 0,
  }),
  write: ({ all, ...f }) => ({
    ...f,
    pages_domain: f.pages_domain.trim().toLowerCase(),
    domain_target: f.domain_target.trim().toLowerCase(),
    releases_keep: all ? 0 : f.releases_keep,
    traffic_minute_hours: none(f.traffic_minute_hours, HOUR),
    traffic_hour_days: none(f.traffic_hour_days, DAY),
  }),
};

function whoMoves(facts: SitesFacts | undefined): { sites: string; one: boolean } {
  if (!facts) return { sites: "All sites and applications", one: false };
  const { sites, applications } = facts;
  return { sites: plural(sites, "site") + (applications ? ` and ${plural(applications, "application")}` : ""), one: sites === 1 && applications === 0 };
}

function moved(was: SitesForm, now: SitesForm, facts: SitesFacts | undefined): Risk[] {
  const to = now.pages_domain.trim().toLowerCase();
  if (!was.pages_domain || to === was.pages_domain || facts?.sites === 0) return [];
  const { sites, one } = whoMoves(facts);
  const own = "Sites with their own domain keep it.";
  if (!to) return [{ title: "Remove the pages domain?", text: `${sites} ${one ? "loses its" : "lose their"} address under ${was.pages_domain}. ${own}`, act: "Remove domain" }];
  return [{ title: "Change the address of every site?", text: `${sites} ${one ? "moves" : "move"} from ${was.pages_domain} to ${to}. Links to the old addresses stop working. ${own}`, act: "Change addresses" }];
}

/** The number whose loss is asked about, or null while a save deletes nothing that is kept today. */
export function deletesMore(was: SitesForm, now: SitesForm): number | null {
  if (now.all || now.releases_mode !== "delete" || now.releases_keep === null) return null;
  const before = was.all || was.releases_mode !== "delete" ? Infinity : (was.releases_keep ?? Infinity);
  return now.releases_keep < before ? now.releases_keep : null;
}

export function sitesRisks(was: SitesForm, now: SitesForm, facts: SitesFacts | undefined, preview: KeepPreview | undefined): Risk[] {
  const less = deletesMore(was, now);
  if (less === null || preview?.releases === 0) return moved(was, now, facts);
  const what = preview ? `about ${plural(preview.releases, "release")} of ${plural(preview.sites, "site")}` : "all releases older than the ones you keep";
  return [...moved(was, now, facts), { title: "Delete older releases?", text: `The next cleanup deletes ${what}. This cannot be undone.`, act: "Delete releases" }];
}

export const PLACEHOLDERS = [
  { word: "domain", means: "The full domain, such as shop.example.com" },
  { word: "zone", means: "The parent domain, such as example.com" },
  { word: "name", means: "The subdomain, such as shop" },
  { word: "www", means: "The domain with www., such as www.shop.example.com" },
  { word: "address4", means: "The first IPv4 address above" },
  { word: "address6", means: "The first IPv6 address above" },
];

/** Words in double braces that nothing is filled in for. */
export function unknownWords(text: string): string[] {
  const found = [...text.matchAll(/\{\{\s*(\w+)\s*\}\}/g)].map((m) => m[1]!);
  return [...new Set(found)].filter((w) => !PLACEHOLDERS.some((p) => p.word === w));
}
