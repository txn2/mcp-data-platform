// A site's releases as the routes answer them, and the release list's paging
// (#3091). Re-exported by ./sites.

export interface SiteRedirect {
  from: string;
  to: string;
  status: number;
}

export interface SiteRelease {
  id: string;
  number: number;
  source: string;
  note: string;
  file_count: number;
  total_bytes: number;
  redirects: SiteRedirect[];
  created_by: string;
  created_at: string;
  served_in: string[];
  /** The release this one was derived from, 0 or absent for a whole file set. */
  base?: number;
  /** True once the daily cleanup removed its files (#2602); it stays listed as history. */
  pruned?: boolean;
  pruned_at?: string;
  /**
   * What keeps it: environment names whose limit keeps it, "application <name>"
   * for an application release pinning it, "approval" for a pending request.
   * Empty for a removed release and for one the next cleanup removes.
   */
  kept_by: string[];
  /** What it changed from the release numbered before it (#2895); absent when that release's files were removed first. */
  changes?: { added: number; changed: number; removed: number; size_change: number };
}

export interface SiteFile {
  path: string;
  sha256?: string;
  content_type: string;
  size: number;
  gzip_size?: number;
  brotli_size?: number;
}

/** One release with its files and every move that put it into an environment or took it out, newest first (#2895). */
export type SiteReleaseDetail = SiteRelease & { files: SiteFile[]; deployments: SiteDeployment[]; warnings?: SiteWarning[] };

/** Something a release's source holds or reads to no effect (#2960). */
export interface SiteWarning {
  file: string;
  line?: number;
  message: string;
}

export interface SiteComparison {
  from: number;
  to: number;
  changed: string[];
  added: string[];
  removed: string[];
  redirects_added: SiteRedirect[];
  redirects_removed: SiteRedirect[];
}

export interface SiteDeployment {
  environment: string;
  action: string;
  from_release: number;
  to_release: number;
  actor: string;
  /** What a status change said, or a rename's old name; whose decision moved it (#2643); a removed environment's (#2630). */
  detail?: string;
  decided_by?: "elicitation" | "approval" | "environment_setting";
  removed?: boolean;
  created_at: string;
}

/** The releases a page of a site's release list holds (#3091). */
export interface ReleaseQuery {
  /** Only the releases whose note or a file the release wrote holds it (#2895). */
  find?: string;
  /** Only the releases this environment has served. */
  environment?: string;
  /** How many matching releases to skip, newest first. */
  offset?: number;
  /** How many to answer, at most RELEASE_PAGE_MAX; the server answers RELEASE_PAGE without it. */
  limit?: number;
}

/** One page of a site's releases and how many match in all (#3091). */
export interface SiteReleasePage {
  releases: SiteRelease[];
  total: number;
  limit: number;
  offset: number;
}

/** How many releases a page of the release list holds, and the most one request answers (#3091). */
export const RELEASE_PAGE = 20;
export const RELEASE_PAGE_MAX = 200;

/** A release list request's query string, "" when it names nothing (#3091). */
export function releaseQueryString({ find = "", environment = "", offset = 0, limit = 0 }: ReleaseQuery): string {
  const params = new URLSearchParams();
  if (find) params.set("find", find);
  if (environment) params.set("environment", environment);
  if (offset) params.set("offset", String(offset));
  if (limit) params.set("limit", String(limit));
  const q = params.toString();
  return q ? `?${q}` : "";
}
