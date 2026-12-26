import type { ScanKind } from "@/api/admin/hooks/catalogScans";
import { plural, sayDate, sayHour } from "@/lib/values";

const KINDS: Record<ScanKind, string> = { trino: "Trino", api: "API", graphql: "GraphQL" };

export const kindWord = (kind: string) => KINDS[kind as ScanKind] ?? kind;

/** "21 tables and views", "1 operation" */
export const sayFound = (kind: string, n: number) => (kind === "trino" ? plural(n, "table or view", "tables and views") : plural(n, "operation"));

const NAME_MOST = 60;
export const short = (text: string, most = NAME_MOST) => (text.length > most ? `${text.slice(0, most - 1)}…` : text);
export const quoted = (text: string) => `“${short(text)}”`;

const DAY = 86_400_000;
const midnight = (at: Date) => new Date(at.getFullYear(), at.getMonth(), at.getDate()).getTime();

/** "today at 7:55 PM", "tomorrow at 1:10 AM", "December 3 at 9:00 AM" */
export function sayMoment(at: Date, now = new Date()): string {
  const days = Math.round((midnight(at) - midnight(now)) / DAY);
  const day = { [-1]: "yesterday", 0: "today", 1: "tomorrow" }[days] ?? `on ${sayDate(at, now)}`;
  return `${day} at ${sayHour(at)}`;
}

/** When the next scan of everything starts. One that is due waits for the portal to look, which it does each minute. */
export function sayNext(at: string, now = new Date()): string {
  const next = new Date(at);
  return next.getTime() <= now.getTime() ? "The next scan starts within a minute." : `The next scan starts ${sayMoment(next, now)}.`;
}

const UNITS: Record<string, number> = { h: 3600, m: 60, s: 1 };

/** Seconds in a time as the server writes it: "6h0m0s", "90m". */
export const readInterval = (text: string) => [...text.matchAll(/(\d+(?:\.\d+)?)([hms])(?!s)/g)].reduce((sum, [, n, unit]) => sum + Number(n) * UNITS[unit!]!, 0);

/** "every hour", "every 6 hours", "once a day", "every 90 minutes" */
export function sayEvery(seconds: number): string {
  if (seconds === 3600) return "every hour";
  if (seconds === 86_400) return "once a day";
  if (seconds % 86_400 === 0) return `every ${plural(seconds / 86_400, "day")}`;
  if (seconds % 3600 === 0) return `every ${plural(seconds / 3600, "hour")}`;
  return `every ${plural(Math.round(seconds / 60), "minute")}`;
}
