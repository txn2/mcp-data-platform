import type { ApprovalRequest } from "./approvals";
import type { Routing } from "./siteRouting";

// A site's domains as the routes answer and take them. Re-exported by ./sites.

export interface SiteDomain {
  hostname: string;
  site_id?: string;
  site?: string;
  environment?: string;
  application?: string;
  /** Answers anyone at this hostname (#2619); a domain is private unless set public. */
  public: boolean;
  /** The environment's canonical domain (#2687); the redirect domains send visitors here. */
  primary?: boolean;
  /** serve (the release is served here) or redirect (a permanent redirect to the primary). */
  mode?: DomainMode;
  /** The primary a redirect domain sends visitors to. */
  redirects_to?: string;
  created_by: string;
  created_at: string;
  routing?: Routing; // the routing script's status (#2659); absent when no script is chosen
}

export type DomainMode = "serve" | "redirect";

/** What adding a domain or changing its access did: done, or waiting on Approvals. */
export interface DomainResult extends SiteDomain {
  status: "done" | "awaiting_approval";
  approval?: ApprovalRequest;
}

export interface DomainBody {
  hostname: string;
  environment: string;
  /** Adds it public: the owner's or an administrator's, through Approvals where the environment requires approval. */
  public?: boolean;
  reason?: string;
  /** Where an environment the domain creates goes (#2617). */
  after?: string;
  /** Adds it as its environment's primary, or set to redirect to the primary (#2687). */
  primary?: boolean;
  mode?: DomainMode;
}
