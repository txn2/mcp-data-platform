import { plural } from "@/lib/values";

// What the parts of an application database's page call things.

const MINUTE = 60;
const HOUR = 3600;
const DAY = 86_400;

/** "40 seconds", "14 minutes", "3 hours", "2 days": how long, for a sentence. */
export function spell(seconds: number): string {
  if (seconds < 1.5 * MINUTE) return plural(Math.max(1, Math.round(seconds)), "second");
  if (seconds < 1.5 * HOUR) return plural(Math.round(seconds / MINUTE), "minute");
  if (seconds < 1.5 * DAY) return plural(Math.round(seconds / HOUR), "hour");
  return plural(Math.round(seconds / DAY), "day");
}

/** The schema that everything is in when nobody chose another needs no mention. */
export const shortName = (name = ""): string => name.replace(/^public\./, "");

/** "a", "a and b", "a, b and c" */
export const listed = (items: string[]): string => (items.length < 2 ? items.join("") : `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`);

export const upper = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1);

/** What the server says for the database, as a sentence of its own. */
export const said = (error: unknown): string => {
  const text = (error as { message?: string } | null)?.message ?? "";
  return text ? `${upper(text).replace(/\.$/, "")}.` : "";
};
