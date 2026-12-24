import type { FileVersion } from "@/api/portal/hooks/fileVersions";
import { truncationOf } from "./truncation";
import { sayCount, sayMomentInFull, sayWhen } from "./values";

/** Whether a version holds all of its content. Part of one is never compared: what is missing would read as removed. */
export const completeVersion = (v: FileVersion): boolean => !truncationOf(v.metadata);

export const newestFirst = <V extends FileVersion>(versions: V[]): V[] => [...versions].sort((a, b) => b.version - a.version);

/** The version a change is read against: the last one before it that is whole. */
export function versionBefore<V extends FileVersion>(versions: V[], version: number): V | undefined {
  return newestFirst(versions).find((v) => v.version < version && completeVersion(v));
}

export interface ComparePair {
  from: number;
  to: number;
}

/** What Compare opens on: the current version and the one before it, or the newest two that are whole. */
export function pairToCompare(versions: FileVersion[], current: number): ComparePair | null {
  const [newest, next] = newestFirst(versions).filter(completeVersion);
  if (!newest || !next) return null;
  const now = versions.find((v) => v.version === current);
  const before = now && completeVersion(now) && versionBefore(versions, current);
  return before ? { from: before.version, to: current } : { from: next.version, to: newest.version };
}

/** What is known of a file's versions as a whole. */
export interface VersionMarks {
  current?: number;
  /** The one visitors are shown. */
  published?: number;
  /** The one somebody was asked to approve. */
  waiting?: number;
}

export function versionName(v: FileVersion, { current, waiting }: VersionMarks): string {
  if (v.version === waiting) return `Version ${v.version} (waiting for approval)`;
  return `Version ${v.version}${v.version === current ? " (current)" : ""}`;
}

/** Everything a person may look for one by: its number, who made it, when, what they wrote. */
function saidOf(v: FileVersion, who: string, marks: VersionMarks): string {
  const at = new Date(v.created_at);
  return [
    versionName(v, marks),
    v.version === marks.published && "what visitors see",
    !completeVersion(v) && "incomplete",
    v.change_summary,
    who,
    v.created_by,
    sayWhen(at),
    sayMomentInFull(at),
  ].filter(Boolean).join(" ").toLowerCase();
}

/** The versions that hold every word, the one with that number first. */
export function findVersions<V extends FileVersion>(versions: V[], typed: string, nameOf: (v: V) => string, marks: VersionMarks): V[] {
  const words = typed.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return versions;
  const number = Number(/\d+/.exec(typed)?.[0]);
  const found = versions.filter((v) => {
    const said = saidOf(v, nameOf(v), marks);
    return words.every((w) => said.includes(w));
  });
  return [...found.filter((v) => v.version === number), ...found.filter((v) => v.version !== number)];
}

/** Why only part of a version was kept. */
export function whyIncomplete(v: FileVersion): string {
  const cut = truncationOf(v.metadata);
  if (!cut || cut.limit <= 0) return "The export that made it stopped at a limit";
  const unit = cut.unit.replace(/s$/, "");
  return `The export that made it stopped at its ${unit} limit of ${sayCount(cut.limit)}`;
}
