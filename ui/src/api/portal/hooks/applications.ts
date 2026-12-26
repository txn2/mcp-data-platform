import { useQuery } from "@tanstack/react-query";

import { APPLICATIONS, type AppRow } from "@/api/applications/list";
import type { ServerList } from "@/api/list";
import { apiFetch } from "../client";

// The applications by name, for a page of something else that chooses one. The
// pages of the applications read api/applications.

const MOST = 200;

/** The ones that match a text, by name. */
export async function fetchApplications(text = ""): Promise<AppRow[]> {
  const asked = new URLSearchParams({ ...(text && { q: text }), sort: "name", per_page: String(MOST) });
  return (await apiFetch<ServerList<AppRow>>(`/application-list?${asked}`)).items;
}

export const useApplications = () => useQuery({ queryKey: [...APPLICATIONS, "names"], queryFn: () => fetchApplications() });
