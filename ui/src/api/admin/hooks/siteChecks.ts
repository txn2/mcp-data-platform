import { useMutation, useQuery } from "@tanstack/react-query";

import { saveSetting } from "./settingSections";
import { apiFetch } from "../client";

// What Settings, Sites asks before it is saved (#3517): where a domain leads,
// and which releases a smaller number deletes.

export interface DomainCheck {
  domain: string;
  /**
   * `here` when this portal answered there itself, `another` when something else did at its address, and
   * `unconfirmed` when nothing could be asked. `holds_portal` is refused by the save too.
   */
  state: "here" | "another" | "unconfirmed" | "elsewhere" | "nowhere" | "holds_portal";
  /** The IP addresses it leads to. */
  addresses: string[];
  says: string;
}

const checkDomain = (domain: string) => saveSetting<DomainCheck>("/settings/sites/check-domain", { domain }, undefined, "POST");

const STILL_TRUE_MS = 60_000;

export const useDomainCheck = (domain: string, on: boolean) => useQuery({ queryKey: ["settings", "sites", "domain", domain], queryFn: () => checkDomain(domain), enabled: on, staleTime: STILL_TRUE_MS, retry: false });

export const useLookUpDomain = () => useMutation({ mutationFn: checkDomain });

export interface KeepPreview {
  releases: number;
  sites: number;
}

/** What the next cleanup deletes once each environment keeps only so many. */
export const useKeepPreview = (keep: number | null) =>
  useQuery({ queryKey: ["settings", "sites", "keep", keep], queryFn: () => apiFetch<KeepPreview>(`/settings/sites/keep-preview?${new URLSearchParams({ keep: String(keep) })}`), enabled: keep !== null });

/** The instructions for a domain, filled in, and the same as a request to somebody else. */
export interface DNSGuide {
  dns_instructions?: string;
  dns_prompt?: string;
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
