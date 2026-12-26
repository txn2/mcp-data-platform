import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { ProjectItem } from "./projects";

/** The names of the connections the person sees, for a connection attribute (#3156). */
export function useProjectConnections() {
  return useQuery({
    queryKey: ["projects", "connections"],
    queryFn: () => apiFetch<{ connections: ProjectItem[] }>("/project-connections").then((r) => [...new Set(r.connections.map((c) => c.name))]),
  });
}
