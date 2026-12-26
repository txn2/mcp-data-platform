import type { Param } from "@/api/automations/one";
import { sayCount, sayDate } from "@/lib/values";

// The values of a run: what a person filled in, as the server takes it.

export type Values = Record<string, unknown>;
export interface Range {
  from: string;
  to: string;
}

const RUN_DAY = "${fire_date}";
/** Ranges that move with the run of a schedule. */
export const WEEK_BEFORE: Range = { from: "${fire_date-7}", to: "${fire_date-1}" };
export const MONTH_BEFORE: Range = { from: "${last_month_first}", to: "${last_month_last}" };

export const nameOf = (p: Param) => p.label || p.name;

const TYPE: Record<string, string> = { string: "Text", int: "Whole number", float: "Number", bool: "Yes or no", enum: "Choice", date: "Date", date_range: "First and last day", list: "List", connection: "Connection", resource: "File", secret: "Secret" };
export const sayType = ({ type }: Param): string => TYPE[type] ?? "Text";

/** "The day of the run" is 0, "7 days before the run" is 7. Null for a day that stays the same. */
export function daysBefore(value: unknown): number | null {
  const found = typeof value === "string" ? /^\$\{fire_date(?:-(\d{1,3}))?\}$/i.exec(value) : null;
  return found ? Number(found[1] ?? 0) : null;
}
export const runDay = (before: number) => (before > 0 ? `\${fire_date-${before}}` : RUN_DAY);

export const rangeOf = (value: unknown): Range => {
  const { from = "", to = "" } = (value ?? {}) as Partial<Range>;
  return { from, to };
};
export const sameRange = (a: Range, b: Range) => a.from === b.from && a.to === b.to;

/** The questions that a person answers, in the order and the groups of who wrote them. */
export const asked = (params: Param[] = []) => params.filter((p) => !p.bind).sort((a, b) => (a.order ?? 0) - (b.order ?? 0));

const blank = (v: unknown) => v === undefined || v === null || v === "" || (Array.isArray(v) && v.length === 0) || (typeof v === "object" && !Array.isArray(v) && !rangeOf(v).from && !rangeOf(v).to);

function start(p: Param, scheduled: boolean): unknown {
  if (p.default !== undefined) return p.default;
  if (p.type === "bool") return false;
  if (!scheduled) return undefined;
  if (p.type === "date") return RUN_DAY;
  return p.type === "date_range" ? WEEK_BEFORE : undefined;
}

/** What the form opens with: earlier values, else the usual ones. */
export const startValues = (params: Param[] = [], earlier: Values = {}, scheduled = false): Values =>
  Object.fromEntries(asked(params).map((p) => [p.name, earlier[p.name] ?? start(p, scheduled)]));

/** Without what was left empty, so that the usual value counts. */
export const toSend = (params: Param[] = [], values: Values): Values => Object.fromEntries(asked(params).flatMap((p) => (blank(values[p.name]) ? [] : [[p.name, values[p.name]]])));

export const isUsual = (p: Param) => !p.required || p.default !== undefined;

/** Two calendar days as text sort like days. */
export const sayDay = (day: string): string => (/^\d{4}-\d\d-\d\d$/.test(day) ? sayDate(new Date(`${day}T12:00:00`)) : day);

export function sayDayValue(value: string): string {
  const before = daysBefore(value);
  if (before === null) return sayDay(value);
  if (before === 0) return "The day of the run";
  return before === 1 ? "The day before the run" : `${before} days before the run`;
}

export function sayRange(range: Range): string {
  if (sameRange(range, WEEK_BEFORE)) return "The 7 days before the run";
  if (sameRange(range, MONTH_BEFORE)) return "The month before the run";
  return `${sayDayValue(range.from)} to ${sayDayValue(range.to)}`;
}

const MOST = 30;

const sayList = (list: unknown[]) => `${list.slice(0, MOST).map(String).join(", ")}${list.length > MOST ? ` and ${sayCount(list.length - MOST)} more` : ""}`;

/** A value as a person reads it. */
export function sayValue(value: unknown, type?: string): string {
  if (blank(value)) return "Empty";
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (Array.isArray(value)) return sayList(value);
  if (typeof value === "object") return "from" in value! ? sayRange(rangeOf(value)) : JSON.stringify(value);
  return type === "date" ? sayDayValue(String(value)) : String(value);
}

/** What is allowed for a number or a day, "From 1 to 90." */
export function sayAllowed(min: Param["min"], max: Param["max"], say: (v: number | string) => string, more = "or more"): string {
  if (min !== undefined && max !== undefined) return `From ${say(min)} to ${say(max)}.`;
  if (max !== undefined) return `Up to ${say(max)}.`;
  return min === undefined ? "" : `${say(min)} ${more}.`;
}

/** The pattern is anchored by the server, so it is here. */
export function fits(pattern: string | undefined, text: string): boolean {
  if (!pattern) return true;
  try {
    return new RegExp(`^(?:${pattern})$`, "u").test(text);
  } catch {
    // The server reads patterns that a browser does not. It says so then.
    return true;
  }
}
