import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { DNSGuide } from "./siteDomainTypes";

// The DNS instructions filled in for a hostname being added to a site (#3136),
// asked for as the person types it into Add domain. Only someone who may
// manage the site is answered.
export function useSiteDNSFor(site: string, hostname: string, enabled: boolean) {
  return useQuery({
    queryKey: ["sites", site, "dns-instructions", hostname],
    queryFn: () => apiFetch<DNSGuide>(`/sites/${encodeURIComponent(site)}/dns-instructions?hostname=${encodeURIComponent(hostname)}`),
    enabled,
    staleTime: 30_000,
  });
}
