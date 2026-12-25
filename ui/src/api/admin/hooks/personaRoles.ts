import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";

/** A persona, as other things name it. */
export interface PersonaRef {
  name: string;
  display_name: string;
}

/** A role, with who has it and what it opens. */
export interface AccessRole {
  role: string;
  people: number;
  /** A sign-in has brought it, or somebody was given it. */
  seen: boolean;
  gives: PersonaRef[];
  /** How many automations are shared with it. */
  automations: number;
}

/** Every role the platform knows (#3479). */
export const useAccessRoles = (enabled = true) =>
  useQuery({ queryKey: ["personas", "roles"], queryFn: () => apiFetch<{ roles: AccessRole[] }>("/personas/roles").then((a) => a.roles), enabled });
