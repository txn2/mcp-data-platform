import { useQueries, useQuery } from "@tanstack/react-query";

import { one } from "@/api/automations/keys";
import { apiFetch } from "../client";

// What a request is about, read for the person who decides it (#3332): the
// code of two versions of an automation, and the redirects of two releases.

const versionSource = (script: string, version: number) => ({
  queryKey: [...one(script), "source", version],
  queryFn: () => apiFetch<{ source: string }>(`/scripts/${encodeURIComponent(script)}/versions/${version}`).then((v) => v.source),
  retry: false,
  staleTime: Infinity,
});

/** The code of a version, and of the one it is compared with. Version 0 is none. */
export function useSources(script: string, before: number, after: number) {
  return useQueries({
    queries: [before, after].filter((v) => v > 0).map((v) => versionSource(script, v)),
    combine: (all) => ({
      before: before > 0 ? all[0]?.data : undefined,
      after: all[all.length - 1]?.data,
      failed: all.some((q) => q.isError),
      trying: all.some((q) => q.isFetching),
      again: () => all.filter((q) => q.isError).forEach((q) => void q.refetch()),
    }),
  });
}

export interface MovedAddress {
  from: string;
  to: string;
  status: number;
}

/** The redirects that differ between two releases of a site. */
export const useChangedRedirects = (site: string, from: number, to: number) =>
  useQuery({
    queryKey: ["sites", site, "compare", from, to],
    queryFn: () => apiFetch<{ redirects_added?: MovedAddress[]; redirects_removed?: MovedAddress[] }>(`/sites/${encodeURIComponent(site)}/compare?from=${from}&to=${to}`),
    enabled: from > 0,
    retry: false,
  });
