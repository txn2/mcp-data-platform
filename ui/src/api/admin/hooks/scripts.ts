import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";

/** The code of one version of an automation, for an administrator who approves it. */
export function useScriptVersionDetail(id: string, version: number | null) {
  return useQuery({
    queryKey: ["admin", "scripts", id, "versions", version],
    queryFn: () => apiFetch<{ version: { source: string } }>(`/scripts/${encodeURIComponent(id)}/versions/${version}`),
    enabled: version !== null,
  });
}
