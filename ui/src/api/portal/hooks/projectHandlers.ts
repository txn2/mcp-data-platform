import { useQuery } from "@tanstack/react-query";

import type { OfHandler } from "@/api/automations/of";
import { apiFetch } from "../client";
import { PROJECTS } from "./projectHeader";

/** An automation that something in the project starts, as everyone on the team reads it (#3740). */
export interface ProjectHandler extends Pick<OfHandler, "handler" | "enabled" | "events" | "only_when" | "sub_projects"> {
  automation: { id: string; name: string; can_open: boolean };
  owner: { email: string; name: string };
  runs: number;
  last?: { id: string; status: "succeeded" | "failed" | "running"; at: string; error?: string };
  /** What happened in the last day and started no run. */
  not_run?: { count: number; at: string; reason: string };
  /** Why it does not run any more. */
  stopped?: string;
}

export const useProjectHandlers = (project: string) =>
  useQuery({ queryKey: [...PROJECTS, project, "handlers"], queryFn: () => apiFetch<{ handlers: ProjectHandler[] }>(`/projects/${encodeURIComponent(project)}/handlers`), select: (r) => r.handlers });
