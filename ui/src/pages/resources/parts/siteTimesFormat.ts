import type { Resource } from "@/api/resources/types";
import { sayHour, sayShortDate } from "@/lib/values";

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

/** "Mar 1, 8:00 AM", with the year when it is not this one. */
export const siteTime = (iso: string, now = new Date()): string => `${siteDay(iso, now)}, ${sayHour(new Date(iso))}`;

const siteDay = (iso: string, now: Date): string => sayShortDate(new Date(iso), now);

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
