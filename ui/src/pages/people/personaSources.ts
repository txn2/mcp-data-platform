import type { PersonDetail, PersonRow, PersonaRef } from "@/api/admin/types";
import { day } from "./peopleText";

// Where each of a person's personas came from (#3561): a role their identity
// provider sent, a role added here, or an assignment here.

export interface PersonaFrom {
  text: string;
  role?: string;
}

export interface PersonaLine {
  name: string;
  label: string;
  external: boolean;
  /** Whether the person holds it now. */
  applied: boolean;
  from: PersonaFrom[];
}

const labelOf = (r: PersonaRef) => r.display_name || r.name;

/** personaLines are the personas a person holds, then the assigned ones that do not apply. */
export function personaLines(p: PersonDetail): PersonaLine[] {
  const held = new Set(p.personas.map((r) => r.name));
  const refs = [...p.personas, ...p.assigned_personas.filter((r) => !held.has(r.name))];
  return refs.map((r) => ({
    name: r.name,
    label: labelOf(r),
    external: !!r.external,
    applied: held.has(r.name),
    from: sourcesOf(p, r.name),
  }));
}

function sourcesOf(p: PersonDetail, name: string): PersonaFrom[] {
  const roles = p.role_grants
    .filter((g) => g.persona === name)
    .map((g) => ({ text: g.assigned ? "Role added here" : "Identity provider role", role: g.role }));
  const given = p.persona_assignments
    .filter((a) => a.persona === name)
    .map((a) => ({ text: `Assigned by ${a.assigned_by}${a.assigned_at ? `, ${day(a.assigned_at)}` : ""}` }));
  const out = [...roles, ...given];
  // A role that reaches a persona only through a mapping is not listed as
  // granting it.
  if (out.length === 0 && p.identity_provider_personas.some((r) => r.name === name)) {
    return [{ text: "Identity provider roles" }];
  }
  return out;
}

/** notApplied are the assigned personas the person does not hold now, by the name shown. */
export function notApplied(p: Pick<PersonRow, "personas" | "assigned_personas">): string[] {
  return p.assigned_personas.filter((a) => !p.personas.some((r) => r.name === a.name)).map(labelOf);
}

/** heldAlone is the external persona a person holds, which nothing is added to. */
export function heldAlone(p: Pick<PersonRow, "personas">): string | undefined {
  const external = p.personas.find((r) => r.external);
  return external && labelOf(external);
}
