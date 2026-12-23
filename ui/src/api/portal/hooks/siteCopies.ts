import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { Site } from "./sites";

// A separate site made from a copy of another (#3256). Re-exported by ./sites.

const copies = (site: string) => `/sites/${encodeURIComponent(site)}/copies`;

/** The resource folders a copy takes: served as pages, served as files, and an environment's own in place of either. */
export interface CopiedFolders {
  content: number;
  media: number;
  own: number;
}

/** What a copy of a site takes: the environments it can start from, the default first. */
export interface SiteCopyPlan {
  from: { environment: "prod" | "dev"; release: number; files: number }[];
  folders: CopiedFolders;
}

/** One thing the original has that the copy does not. */
export interface NotCopied {
  what: "domains" | "access" | "applications";
  names: string[];
}

export interface SiteCopied extends Site {
  release: number;
  address: string;
  files: number;
  folders: CopiedFolders;
  copied_from: { site: string; environment: string; release: number };
  not_copied: NotCopied[];
}

export function useSiteCopyPlan(site: string) {
  return useQuery({
    queryKey: ["sites", site, "copy-plan"],
    retry: false,
    queryFn: () => apiFetch<SiteCopyPlan>(`${copies(site)}/plan`),
  });
}

export function useNewSiteFrom(site: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: { name: string; description: string; from: string }) => apiFetch<SiteCopied>(copies(site), { method: "POST", body: JSON.stringify(b) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["sites"] }),
  });
}
