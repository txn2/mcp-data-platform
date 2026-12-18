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
  /** The certificate the domain last served (#3114); absent until its first check. */
  certificate?: Certificate;
}

export type CertificateState = "issued" | "expiring" | "expired" | "not_served" | "private";

/**
 * What the platform last read of the certificate a domain serves (#3114), from
 * one TLS handshake on port 443. A name resolving to a private address is
 * never connected to and is "private".
 */
export interface Certificate {
  state: CertificateState;
  /** The issuing organization and its common name. */
  issuer?: string;
  not_after?: string;
  days_left?: number;
  /** Why the last check failed, or what is wrong with the certificate served. */
  last_error?: string;
  /** The addresses the name resolved to. */
  addresses: string[];
  /**
   * The Domain addresses an administrator saved (#3137), present only on a
   * certificate not served or expired whose name resolves to none of them.
   */
  expected?: string[];
  checked_at: string;
}

/** What Check again answered: checked is false within a minute of the last, with when the next is taken. */
export interface CertificateCheck {
  hostname: string;
  certificate: Certificate;
  checked: boolean;
  next_check_at?: string;
}

export type DomainMode = "serve" | "redirect";

/**
 * DNS instructions filled in for one hostname (#3136): the administrator's
 * text with its placeholders filled, and the prompt for a DNS provider's
 * assistant, absent until the hostname is valid. Both absent with none saved.
 */
export interface DNSGuide {
  dns_instructions?: string;
  dns_prompt?: string;
}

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
