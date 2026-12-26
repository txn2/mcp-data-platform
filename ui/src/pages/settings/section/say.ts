import type { Recipients } from "@/api/admin/hooks/settingSections";
import { plural } from "@/lib/values";
import { recipientsOf } from "./recipients";

// How the values of settings read in a sentence, and how the server's units
// become the ones a person types.

export const DAY = 86_400;
export const HOUR = 3600;
export const MINUTE = 60;

const UNITS: [number, string][] = [[DAY, "day"], [HOUR, "hour"], [MINUTE, "minute"], [1, "second"]];

/** "2 days", "1 hour 30 minutes": exact, since it is what gets saved. */
export function sayTime(seconds: number | null, empty = "empty"): string {
  if (seconds === null) return empty;
  let rest = seconds;
  const said: string[] = [];
  for (const [size, name] of UNITS) {
    const n = Math.floor(rest / size);
    if (n > 0) said.push(plural(n, name));
    rest -= n * size;
  }
  return said.join(" ") || "0 seconds";
}

/** 0 on the server is an empty box. */
export const some = (n: number | undefined, size = 1): number | null => (n ? n * size : null);
/** An empty box is 0 on the server. */
export const none = (n: number | null, size = 1): number => (n === null ? 0 : n / size);

export interface Told {
  recipients: Recipients;
}
export const toldOf = (s: { recipients?: Partial<Recipients> }): Told => ({ recipients: recipientsOf(s.recipients) });
