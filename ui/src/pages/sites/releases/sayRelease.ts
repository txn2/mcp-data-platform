import type { FileChange, ReleaseMove, ReleaseRow } from "@/api/sites/releases";
import { plural, sayCount } from "@/lib/values";

// What a release changed, where it came from and where it went, in words.

export const CHANGE_WORDS: Record<FileChange, string> = { added: "Added", changed: "Changed", deleted: "Deleted" };

/** "4 files: 1 added, 3 changed". */
export function sayChanges(changes: ReleaseRow["changes"]): string {
  if (!changes) return "First release";
  const parts = ([["added", changes.added], ["changed", changes.changed], ["deleted", changes.removed]] as const).filter(([, n]) => n > 0);
  if (parts.length === 0) return "No file changes";
  const all = plural(parts.reduce((sum, [, n]) => sum + n, 0), "file");
  return parts.length === 1 ? `${all} ${parts[0]![0]}` : `${all}: ${parts.map(([word, n]) => `${sayCount(n)} ${word}`).join(", ")}`;
}

/** "From the branch winter-colors, release 3", or "" for files that somebody published. */
export function sayOrigin(origin: ReleaseRow["origin"]): string {
  if (!origin) return "";
  const from = { branch: `From the branch ${origin.name}`, website: `Copied from ${origin.name}`, site: `Copied from the site ${origin.name}` }[origin.kind];
  return origin.release ? `${from}, release ${sayCount(origin.release)}` : from;
}

type Say = (environment: string, move: ReleaseMove) => string;
const CAME: Record<string, Say> = {
  publish: (e) => `Published to ${e}`,
  branch: (e) => `Released to ${e} from a branch`,
  promote: (e) => `Promoted to ${e}`,
  rollback: (e) => `${e} rolled back to this release`,
  application: (e) => `Released to ${e} for an application`,
  offline: (e) => `${e} taken offline`,
  online: (e) => `${e} online again`,
  redirect: (e) => `${e} redirected`,
  rename: (e, m) => (m.detail ? `${m.detail} renamed to ${e}` : `${e} renamed`),
};

/** What one move did to a release. */
export function sayMove(move: ReleaseMove, number: number): string {
  const { environment: e, to_release: to, action } = move;
  if (to === number) return CAME[action]?.(e, move) ?? `Released to ${e}`;
  return action === "rollback" ? `${e} rolled back to release ${sayCount(to)}` : `Replaced in ${e} by release ${sayCount(to)}`;
}

/** Whose decision it was, where an assistant asked for it. */
export const DECIDED: Record<string, string> = {
  elicitation: "Requested by an assistant, confirmed by the person",
  approval: "Requested by an assistant, approved by a person",
  environment_setting: "Done by an assistant",
};

const names = (list: string[]) => (list.length < 2 ? list.join("") : `${list.slice(0, -1).join(", ")} and ${list[list.length - 1]}`);

/** Why its files are still there. */
export function sayKept(r: Pick<ReleaseRow, "served_in" | "kept_by">): string {
  if (r.served_in.length > 0) return `${names(r.served_in)} ${r.served_in.length === 1 ? "uses" : "use"} this release`;
  if (r.kept_by.length > 0) return `${names(r.kept_by)} ${r.kept_by.length === 1 ? "keeps" : "keep"} this release for rollback`;
  return "No environment keeps this release";
}
export const inUse = (served: string[]) => (served.length === 0 ? "" : `${names(served)} ${served.length === 1 ? "uses" : "use"} this release`);
