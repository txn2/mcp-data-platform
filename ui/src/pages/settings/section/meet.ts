import type { SectionView } from "@/api/admin/hooks/settingSections";
import { sameValue } from "@/lib/detail";
import { changesOf, type Risk, type SettingField } from "@/lib/settings";

// What was typed and what somebody else saved meanwhile (#3502).

/** One setting of a section, and the name the server has for where its value comes from. */
export interface SectionField<T> extends SettingField<T> {
  /** Its name in the server's answer, where the form has another. */
  from?: string;
  /** There is no value that most have, so none is offered. */
  noUsual?: boolean;
}

export interface SectionPlan<S, T, F> {
  id: string;
  /** The route that saves it. */
  path: string;
  fields: SectionField<T>[];
  /** What the server has, as the form holds it. */
  read: (settings: S) => T;
  /** What the form holds, as the server takes it. */
  write: (form: T, was: T) => unknown;
  /** What a save would do to many people, or for good. */
  risks?: (was: T, now: T, facts: F | undefined) => Risk[];
  /** How soon to ask again, for figures that are still being worked out. */
  again?: (view: SectionView<S, F> | undefined) => number | false;
}

export interface Meeting<T> {
  theirs: T;
  /** What they changed since the reader began. */
  changed: SectionField<T>[];
  /** Nothing they changed says anything else than what the reader has now. */
  agrees: boolean;
}

/** Where what somebody else saved and what the reader typed differ. */
export function meet<T>(fields: SectionField<T>[], was: T, mine: T, theirs: T): Meeting<T> {
  const changed = fields.filter((f) => !sameValue(was[f.id], theirs[f.id]));
  return { theirs, changed, agrees: changed.every((f) => sameValue(theirs[f.id], mine[f.id])) };
}

/** Their values, with those the reader changed put over them. `keep` leaves some of the reader's out. */
export function goOn<T extends object>(fields: SectionField<T>[], was: T, mine: T, theirs: T, keep: (f: SectionField<T>) => boolean = () => true): T {
  const kept = fields.filter((f) => !sameValue(was[f.id], mine[f.id]) && keep(f)).map((f) => [f.id, mine[f.id]]);
  return { ...theirs, ...(Object.fromEntries(kept) as Partial<T>) };
}

export const differs = <T,>(fields: SectionField<T>[], a: T, b: T): boolean => changesOf(fields, a, b).length > 0;
