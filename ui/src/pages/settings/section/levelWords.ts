import { showNumber } from "@/lib/quantity";
import type { Risk } from "@/lib/settings";
import type { SectionField } from "./meet";

// A level at which people get a warning, and one that is critical (#3509,
// #3514, #3515). The server keeps 0 for a level that is off.

export interface Thresholds {
  warning?: number;
  critical?: number;
}

export interface Level {
  warn: number | null;
  critical: number | null;
}

export interface LevelSpec {
  id: string;
  label: string;
  /** Its name inside a sentence: "connections". */
  short: string;
  help: string;
  /** "%", or what is counted: "seconds", "% of a table". */
  unit: string;
  max: number;
  /** Less is worse, such as days that are left. */
  low?: boolean;
  /** Both may be the same number. */
  equal?: boolean;
  decimals?: boolean;
  words?: string;
}

const orNull = (n: number | undefined) => n || null;
export const levelOf = (t: Thresholds | undefined): Level => ({ warn: orNull(t?.warning), critical: orNull(t?.critical) });
export const thresholdsOf = (l: Level): Required<Thresholds> => ({ warning: l.warn ?? 0, critical: l.critical ?? 0 });
export const isOff = (l: Level) => l.warn === null && l.critical === null;

/** "90%", "1 minute", "1,800 seconds" */
export function sayAmount(n: number, unit: string): string {
  const number = showNumber(n);
  if (unit.startsWith("%")) return `${number}%`;
  return `${number} ${n === 1 ? unit.replace(/^indexes$/, "index").replace(/s$/, "") : unit}`;
}

export function sayLevel(l: Level, unit: string): string {
  const said = [l.warn !== null && `warn at ${sayAmount(l.warn, unit)}`, l.critical !== null && `critical at ${sayAmount(l.critical, unit)}`].filter(Boolean);
  return said.length ? said.join(", ") : "off";
}

/** Critical comes after the warning, whichever way worse is. */
export function levelProblem(spec: LevelSpec, warn: number | null, critical: number): string {
  if (warn === null || (spec.equal && critical === warn)) return "";
  const right = spec.low ? critical < warn : critical > warn;
  return right ? "" : `Critical has to be ${spec.low ? "lower" : "higher"} than the warning, ${sayAmount(warn, spec.unit)}.`;
}

/** The settings of a section for its levels. The server's name for each is the level's own. */
export const levelFields = <T>(specs: readonly LevelSpec[]): SectionField<T>[] =>
  specs.map((spec) => ({ id: spec.id as keyof T & string, label: spec.label, say: ((l: Level) => sayLevel(l, spec.unit)) as SectionField<T>["say"] }));

/** The question before levels are emptied that were set. */
export function turnedOff(specs: readonly LevelSpec[], was: (id: string) => Level, now: (id: string) => Level): Risk[] {
  const off = specs.filter((l) => !isOff(was(l.id)) && isOff(now(l.id))).map((l) => l.label);
  return off.length ? [{ title: "Turn off these alerts?", text: `Nobody is told any more about: ${off.join(", ")}.`, act: "Turn them off" }] : [];
}
