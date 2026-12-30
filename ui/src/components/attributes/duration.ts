import { sayNumber } from "@/lib/values";

// A length of time as a person types and reads it (#3711): 1h 30m, 1.5h, 90m or
// 1:30, kept in whole minutes. The server reads it by the same rule, in
// internal/attribute/duration, whose testdata/durations.json both are held to.

export const DURATION_FORMS = "1h 30m, 1.5h, 90m or 1:30";

const COUNT = String.raw`(?:\d{1,6}|\d{1,3}(?:,\d{3}){1,2})`;
const CLOCK = /^(\d{1,6}):([0-5]\d)$/;
const UNITS = new RegExp(String.raw`^(?:(${COUNT}(?:\.\d{1,9})?|\.\d{1,9}) *h)? *(?:(${COUNT}) *m)?$`);
const BARE = new RegExp(String.raw`^(?:${COUNT}(?:\.\d+)?|\.\d+)$`);
const HOUR = 60;
const MOST = 1_000_000 * HOUR;

const tidy = (text: string) => text.trim().toLowerCase();
const number = (s: string | undefined) => (s ? Number(s.replace(/,/g, "")) : 0);

/** The whole minutes a text says. Null for anything else. */
export function minutesOf(text: string): number | null {
  const s = tidy(text);
  const said = CLOCK.exec(s) ?? UNITS.exec(s);
  if (!said || !(said[1] || said[2])) return null;
  const minutes = Math.round(number(said[1]) * HOUR + number(said[2]));
  return minutes < MOST ? minutes : null;
}

/** Minutes as people read them: "45m", "2h", "1h 30m". */
export function sayMinutes(minutes: number): string {
  const [h, m] = [Math.floor(minutes / HOUR), minutes % HOUR];
  const hours = `${sayNumber(h)}h`;
  if (h === 0) return `${m}m`;
  return m === 0 ? hours : `${hours} ${m}m`;
}

/** What is wrong with a length of time as it was typed, or "". */
export function durationProblem(text: string): string {
  if (minutesOf(text) !== null) return "";
  const s = tidy(text);
  if (!BARE.test(s)) return `Write it as ${DURATION_FORMS}.`;
  return `Write ${s}h for hours or ${/^[\d,]+$/.test(s) ? s : Math.round(number(s))}m for minutes.`;
}
