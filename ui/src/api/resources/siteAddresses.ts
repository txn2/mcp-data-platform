import { useQuery } from "@tanstack/react-query";
import { resourceFetch } from "./client";

/** One address a file answers at on a site whose folder holds it (#3568). */
export interface SiteAddress {
  site: string;
  environment: string;
  address: string;
}

export interface SiteAddresses {
  addresses: SiteAddress[];
  /** An address the reader cannot open serves the file too. */
  others: boolean;
}

/** Where a file answers on sites, for its details. */
export function useSiteAddresses(id: string) {
  return useQuery({
    queryKey: ["resources", id, "site-addresses"],
    queryFn: () => resourceFetch<Partial<SiteAddresses>>(`/${encodeURIComponent(id)}/site-addresses`).then((r): SiteAddresses => ({ addresses: r.addresses ?? [], others: r.others === true })),
  });
}
