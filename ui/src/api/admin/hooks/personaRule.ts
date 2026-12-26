import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";

// What somebody gets whose sign-in roles give more than one persona (#3526):
// only the one with the highest priority, or all of them together.

export type Combine = "priority" | "all";

export interface HeldPersona {
  name: string;
  display_name: string;
  priority: number;
  /** For people outside the company: whoever has it has no other. */
  external: boolean;
}

export interface AccessChange {
  email: string;
  name?: string;
  now?: HeldPersona[];
  then?: HeldPersona[];
  gains_connections?: string[];
  loses_connections?: string[];
  gains_tool_names?: string[];
  loses_tool_names?: string[];
}

export interface RulePreview {
  changes: AccessChange[];
  /** How many people can do more, and how many can do less. */
  more: number;
  less: number;
}

/** Whose access a rule would change, by the roles each person had at the last sign-in. */
export const useRulePreview = (combine: Combine, enabled: boolean) =>
  useQuery({ queryKey: ["settings", "persona-rule", combine], queryFn: () => apiFetch<RulePreview>(`/settings/personas/preview?combine=${combine}`), enabled });
