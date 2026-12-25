import { MINUTE, sayTime } from "../section/say";
import type { SectionPlan } from "../section/meet";
import { sayThings } from "../section/Things";

// How long people may test an automation before it is saved (#3528).

export interface Limit {
  persona: string;
  seconds: number;
}

export interface DraftSettings {
  personas?: Limit[];
  /** The most anybody can have. The configuration file sets it. */
  max_seconds?: number;
  /** What everybody has. */
  default_seconds?: number;
  per_person?: number;
  per_replica?: number;
  /** Limits whose persona was deleted since. */
  unknown_personas?: string[];
}

export interface DraftForm {
  personas: Limit[];
}

export const draftPlan = (nameOf: (persona: string) => string): SectionPlan<DraftSettings, DraftForm, object> => ({
  id: "draft-limits",
  path: "/settings/draft-limits",
  fields: [{ id: "personas", label: "Personas that may test for longer", noUsual: true, say: (limits: Limit[]) => sayThings(limits.map((l) => `${nameOf(l.persona)} ${sayTime(l.seconds)}`), "nobody") }],
  read: (s) => ({ personas: s.personas ?? [] }),
  write: (f) => f,
});

export const mostOf = (s: DraftSettings | undefined) => s?.max_seconds ?? 15 * MINUTE;
export const allOf = (s: DraftSettings | undefined) => s?.default_seconds ?? MINUTE;

/** What about a limit does not work any more, or "". */
export function limitTrouble(l: Limit, s: DraftSettings | undefined, known: string[] | undefined): string {
  if (s?.unknown_personas?.includes(l.persona) || (known && !known.includes(l.persona))) return "This persona does not exist any more";
  return l.seconds > mostOf(s) ? `Counts as ${sayTime(mostOf(s))}, the most there can be here` : "";
}
