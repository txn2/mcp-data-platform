import type { Resource } from "@/api/resources/types";

// When sites show a file (#3253), as a person reads it: the times are kept in
// UTC and shown and typed on the reader's own clock.

type Timed = Pick<Resource, "visible_from" | "visible_until">;

/** hasSiteTimes says whether a file's times are anything to its reader: a site makes a page from it, or it has them already. */
export const hasSiteTimes = (r: Timed & Pick<Resource, "on_sites">) => !!(r.on_sites || r.visible_from || r.visible_until);

/** What sites do with a file now, for its badge; null for one always shown. */
export interface SiteState {
  kind: "waiting" | "showing" | "ended";
  variant: "info" | "success" | "muted";
  label: string;
}

const yearOf = (at: Date, now: Date) => (at.getFullYear() === now.getFullYear() ? undefined : ("numeric" as const));

/** "Mar 1, 8:00 AM", with the year when it is not this one. */
export function siteTime(iso: string, now = new Date()): string {
  const at = new Date(iso);
  return at.toLocaleString("en-US", { month: "short", day: "numeric", year: yearOf(at, now), hour: "numeric", minute: "2-digit" });
}

function siteDay(iso: string, now: Date): string {
  const at = new Date(iso);
  return at.toLocaleDateString("en-US", { month: "short", day: "numeric", year: yearOf(at, now) });
}

/** siteState reads a file's times the way a site does: shown from the first until the second. */
export function siteState(r: Timed, now = new Date()): SiteState | null {
  const at = now.getTime();
  if (r.visible_until && Date.parse(r.visible_until) <= at) {
    return { kind: "ended", variant: "muted", label: `Hidden since ${siteDay(r.visible_until, now)}` };
  }
  if (r.visible_from && Date.parse(r.visible_from) > at) {
    return { kind: "waiting", variant: "info", label: `Shows ${siteTime(r.visible_from, now)}` };
  }
  if (r.visible_until) return { kind: "showing", variant: "success", label: `Showing until ${siteDay(r.visible_until, now)}` };
  return null;
}

/** sitesSentence says which sites make a page from a file, before a sentence on its times. */
export function sitesSentence(on: Resource["on_sites"]): string {
  const names = on?.names ?? [];
  if (names.length === 0) return "A site makes a page from this file.";
  if (names.length === 1) return `The site ${names[0]} makes a page from this file.`;
  return `The sites ${names.slice(0, -1).join(", ")} and ${names[names.length - 1]} make pages from this file.`;
}

/** A date and time that is only partly typed, which is neither a time nor none. */
export const INCOMPLETE = "incomplete";

/** localInput is a stored time as a datetime-local field holds it, "" for none. */
export function localInput(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** The two times as the form holds them. */
export interface TimesDraft {
  from: string;
  until: string;
}

/** timesProblem is what is wrong with the times typed, by field; empty when they can be saved. */
export function timesProblem(t: TimesDraft): { from?: string; until?: string } {
  const partly = "Finish the date and time, or clear it.";
  const out: { from?: string; until?: string } = {};
  if (t.from === INCOMPLETE) out.from = partly;
  if (t.until === INCOMPLETE) out.until = partly;
  if (!out.from && !out.until && t.from && t.until && Date.parse(t.until) <= Date.parse(t.from)) {
    out.until = "This is before Show from. Pick a later time.";
  }
  return out;
}

/** timesUpdate names the times that changed: a time as an instant, and "" to clear one; or what stops them being saved. */
export function timesUpdate(r: Timed, t: TimesDraft): { visible_from?: string; visible_until?: string } | { error: string } {
  const problem = timesProblem(t);
  if (problem.from || problem.until) return { error: "Correct the times under On sites, then save." };
  const out: { visible_from?: string; visible_until?: string } = {};
  const instant = (typed: string) => (typed ? new Date(typed).toISOString() : "");
  if (t.from !== localInput(r.visible_from)) out.visible_from = instant(t.from);
  if (t.until !== localInput(r.visible_until)) out.visible_until = instant(t.until);
  return out;
}
