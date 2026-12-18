import { useMutation, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { Project } from "./projects";

/** How a project's linked pages are listed (#3145): a lead's order ([] for A–Z) and the pinned page ("" for none). */
export interface PageArrangement {
  order: string[];
  pinned: string;
}

/** useArrangePages sets the order of a project's linked pages and the one pinned to the top (Lead), for every member. */
export function useArrangePages(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (a: PageArrangement) =>
      apiFetch<Project>(`/projects/${encodeURIComponent(id)}/page-arrangement`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(a),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["projects"] }),
  });
}
