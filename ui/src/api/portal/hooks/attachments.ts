import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";

// AttachingPrompt names a prompt that depends on a resource, for the resource
// detail view's "used by" list.
export interface AttachingPrompt {
  id: string;
  name: string;
  display_name?: string;
  scope: string;
}

interface AttachingPromptsResponse {
  data: AttachingPrompt[];
  total: number;
}

// usePromptsUsingResource answers "what depends on this file?" for the resource
// detail view, so an operator sees the cost before deleting.
export function usePromptsUsingResource(resourceId: string | undefined) {
  return useQuery({
    queryKey: ["portal", "resource-prompts", resourceId ?? ""],
    enabled: Boolean(resourceId),
    queryFn: () =>
      apiFetch<AttachingPromptsResponse>(`/resources/${resourceId}/prompts`),
  });
}
