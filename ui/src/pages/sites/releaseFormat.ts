import type { SiteRelease } from "@/api/portal/hooks/sites";
import { formatBytes } from "./siteFormat";

// How a release's record reads in the Releases list and on its page (#2895).

/** keptByLabel is how one reason a release is kept reads. */
export function keptByLabel(reason: string): string {
  if (reason === "approval") return "Approval";
  if (reason.startsWith("application ")) return `Application ${reason.slice("application ".length)}`;
  if (reason.startsWith("branch ")) return `Branch ${reason.slice("branch ".length)}`;
  return reason;
}

/** branchSource is the branch and release a release came from (#2893), from its source "branch redesign release 18"; undefined for every other. */
export function branchSource(source: string): { branch: string; release: number } | undefined {
  const m = /^branch (\S+) release (\d+)$/.exec(source);
  return m ? { branch: m[1]!, release: Number(m[2]) } : undefined;
}

/** changeFrom names what a release's changes count against. */
export function changeFrom(r: Pick<SiteRelease, "number" | "changes">): string {
  if (r.number <= 1) return "first release";
  if (!r.changes) return `release ${r.number - 1}’s files were removed`;
  return `from ${r.number - 1}`;
}

/** changedFiles is how many files a release added, changed and deleted. */
export function changedFiles(r: Pick<SiteRelease, "changes">): number {
  const c = r.changes;
  return c ? c.added + c.changed + c.removed : 0;
}

/** signedBytes is a size change with its sign: "+1.8 KB", "−42 KB", "No change". */
export function signedBytes(n: number): string {
  if (n === 0) return "No change";
  return `${n > 0 ? "+" : "−"}${formatBytes(Math.abs(n))}`;
}

/** signedCount is a file count change: "+1", "−2", or the same count. */
export function signedCount(n: number): string {
  return n === 0 ? "Same count" : `${n > 0 ? "+" : "−"}${Math.abs(n)}`;
}

/** plural is n and the word, with an s unless n is 1. */
export function plural(n: number, word: string): string {
  return `${n.toLocaleString()} ${word}${n === 1 ? "" : "s"}`;
}

/** One of the four figures at the top of a release's page. */
export interface ReleaseFigure {
  label: string;
  value: string;
  sub: string;
}

type FigureRelease = Pick<SiteRelease, "number" | "changes" | "file_count" | "total_bytes" | "pruned">;

/** filesFigure is a release's file count and its change from the release before it. */
export function filesFigure(r: FigureRelease): ReleaseFigure {
  const c = r.changes;
  let sub = "";
  if (r.pruned) sub = "Files removed; counts kept";
  else if (r.number <= 1) sub = "First release";
  else if (c) sub = `${signedCount(c.added - c.removed)} from release ${r.number - 1}`;
  return { label: "Files", value: r.file_count.toLocaleString(), sub };
}

/** sizeFigure is a release's size and its change from the release before it. */
export function sizeFigure(r: FigureRelease): ReleaseFigure {
  let sub = "";
  if (r.number <= 1) sub = "First release";
  else if (r.changes) sub = `${signedBytes(r.changes.size_change)} from release ${r.number - 1}`;
  return { label: "Size", value: formatBytes(r.total_bytes), sub };
}

/** changedFigure is how many files a release changed from the one before it. */
export function changedFigure(r: FigureRelease): ReleaseFigure {
  if (r.number <= 1) return { label: "Files added", value: plural(r.file_count, "file"), sub: "First release" };
  const label = `Changed from release ${r.number - 1}`;
  const c = r.changes;
  if (!c) return { label, value: "—", sub: changeFrom(r) };
  return { label, value: plural(changedFiles(r), "file"), sub: `${c.changed} changed, ${c.added} added, ${c.removed} deleted` };
}
