// When a shared link ends, and what its page says about it (#3529).

const HOUR = 3_600_000;
const clock = (at: Date) => at.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });

/** "Open until January 5", or with the time on its last day. */
export function openUntil(until: Date, now: Date): string {
  if (until.toDateString() === now.toDateString()) return `Open until ${clock(until)} today`;
  // Within the year ahead the day alone can mean only one date.
  const year = until.getTime() - now.getTime() < 300 * 24 * HOUR ? {} : { year: "numeric" as const };
  return `Open until ${until.toLocaleDateString("en-US", { month: "long", day: "numeric", ...year })}`;
}

export interface LinkEnd {
  over: boolean;
  /** In how many minutes, within the last hour. */
  minutes?: number;
  at?: string;
  /** The line under the title. */
  line: string;
}

export function linkEnd(until: string | undefined, now: Date): LinkEnd {
  if (!until) return { over: false, line: "" };
  const at = new Date(until);
  const left = at.getTime() - now.getTime();
  if (left <= 0) return { over: true, line: "" };
  const line = openUntil(at, now);
  return left < HOUR ? { over: false, minutes: Math.max(1, Math.round(left / 60_000)), at: clock(at), line } : { over: false, line };
}

const longDay = (at: Date) => at.toLocaleDateString("en-US", { month: "long", day: "numeric", year: "numeric" });

/** The line under the name of a page on paper. */
export const printedLine = (sharedBy: string | undefined, changed: Date, now: Date): string =>
  `${sharedBy ? `Shared by ${sharedBy}. ` : ""}Changed ${longDay(changed)}. Printed ${longDay(now)}, ${clock(now)}.`;
