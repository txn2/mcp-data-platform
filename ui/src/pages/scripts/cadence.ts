// Cadence is a schedule as the person who owns the script thinks about it,
// and cron is the wire format underneath (#1307).
//
// The portal used to ask for the cron expression directly. That is a
// developer's input on a page written for the person whose report it is: "0 7 *
// * 1-5" is not something an analyst should have to know, or be able to get
// subtly wrong at 3am on the 31st. So the page offers the cadences people
// actually ask for, and this module is the one place that translates between
// them and the expression the platform stores.
//
// It is deliberately not a general cron library. Anything this module cannot
// express is still settable — the editor keeps an advanced field, and an
// expression an agent wrote through manage_script must render here rather than
// be silently rewritten — so every function below has an honest "custom" answer
// instead of a wrong one.

/** Cadence is the shape of a schedule the builder can express. */
export type Cadence =
  | { kind: "hourly"; minute: number }
  | { kind: "daily"; hour: number; minute: number }
  | { kind: "weekdays"; hour: number; minute: number }
  | { kind: "weekly"; days: number[]; hour: number; minute: number }
  | { kind: "monthly"; day: number; hour: number; minute: number }
  | { kind: "custom"; spec: string };

/** CadenceKind is the choice a person makes before filling in the details. */
export type CadenceKind = Cadence["kind"];

/** DAY_NAMES is cron's day-of-week order: 0 is Sunday. */
export const DAY_NAMES = [
  "Sunday",
  "Monday",
  "Tuesday",
  "Wednesday",
  "Thursday",
  "Friday",
  "Saturday",
] as const;

/** DEFAULT_CADENCE is what a script with no schedule starts from: a daily
 * morning run, which is what most reports turn out to want. */
export const DEFAULT_CADENCE: Cadence = { kind: "daily", hour: 7, minute: 0 };

/** toCron renders a cadence as the five-field expression the platform stores. */
export function toCron(c: Cadence): string {
  switch (c.kind) {
    case "hourly":
      return `${c.minute} * * * *`;
    case "daily":
      return `${c.minute} ${c.hour} * * *`;
    case "weekdays":
      return `${c.minute} ${c.hour} * * 1-5`;
    case "weekly":
      return `${c.minute} ${c.hour} * * ${weekdayList(c.days)}`;
    case "monthly":
      return `${c.minute} ${c.hour} ${c.day} * *`;
    case "custom":
      return c.spec.trim();
  }
}

// weekdayList renders the chosen days in cron's own order, deduplicated. An
// empty selection cannot fire at all, so it falls back to every day rather than
// producing an expression the server would refuse.
function weekdayList(days: number[]): string {
  const chosen = [...new Set(days)].filter((d) => d >= 0 && d <= 6).sort((a, b) => a - b);
  return chosen.length === 0 ? "*" : chosen.join(",");
}

/**
 * fromCron reads an expression back into a cadence, so opening a schedule
 * somebody else set — or an agent set — starts from what it actually does.
 *
 * Anything outside the shapes the builder produces comes back as custom, which
 * is what keeps this from quietly rewriting an expression it does not fully
 * understand.
 */
export function fromCron(spec: string): Cadence {
  const trimmed = spec.trim();
  const fields = trimmed.split(/\s+/);
  if (fields.length !== 5) return custom(trimmed);

  const [min, hr, dom, mon, dow] = fields as [string, string, string, string, string];
  const minute = wholeNumber(min, 0, 59);
  // A month field narrows the cadence to particular months, which the builder
  // does not offer, so anything but "every month" is custom.
  if (minute === null || mon !== "*") return custom(trimmed);

  // Hourly is the one shape with no hour of its own.
  if (hr === "*") {
    return dom === "*" && dow === "*" ? { kind: "hourly", minute } : custom(trimmed);
  }
  const hour = wholeNumber(hr, 0, 23);
  if (hour === null) return custom(trimmed);
  return atTimeOfDay(trimmed, dom, dow, hour, minute);
}

// atTimeOfDay reads the two day fields of an expression whose time of day is
// already known: which days of the month, or which days of the week.
function atTimeOfDay(
  spec: string,
  dom: string,
  dow: string,
  hour: number,
  minute: number,
): Cadence {
  if (dom === "*") return onDaysOfWeek(spec, dow, hour, minute);
  const day = wholeNumber(dom, 1, 31);
  // Both day fields set is cron's OR, not an AND, and the builder has no shape
  // for it.
  if (day === null || dow !== "*") return custom(spec);
  return { kind: "monthly", day, hour, minute };
}

// onDaysOfWeek reads the day-of-week field of a daily-or-weekly expression.
function onDaysOfWeek(spec: string, dow: string, hour: number, minute: number): Cadence {
  if (dow === "*") return { kind: "daily", hour, minute };
  if (dow === "1-5") return { kind: "weekdays", hour, minute };
  const days = dayList(dow);
  return days ? { kind: "weekly", days, hour, minute } : custom(spec);
}

// custom is the honest answer for an expression this module does not model:
// it is kept verbatim, so nothing an agent wrote is rewritten by being read.
function custom(spec: string): Cadence {
  return { kind: "custom", spec };
}

// wholeNumber parses one cron field as a plain number in range, rejecting the
// step, range, and list forms the builder does not produce.
function wholeNumber(field: string, min: number, max: number): number | null {
  if (!/^\d{1,2}$/.test(field)) return null;
  const n = Number(field);
  return n >= min && n <= max ? n : null;
}

// dayList parses a comma-separated day-of-week list, or null when the field is
// any other cron form.
function dayList(field: string): number[] | null {
  const parts = field.split(",");
  const days: number[] = [];
  for (const p of parts) {
    const n = wholeNumber(p, 0, 6);
    if (n === null) return null;
    days.push(n);
  }
  return days.length > 0 ? days : null;
}

/**
 * describe renders a cadence as the sentence a person reads to check it, in
 * their own words rather than cron's. The timezone is named because a schedule
 * means nothing without one: 7am is a different instant in every zone somebody
 * might have meant.
 */
export function describe(c: Cadence, timezone: string): string {
  const zone = timezone.trim() || "UTC";
  switch (c.kind) {
    case "hourly":
      return `Every hour at ${pad(c.minute)} minutes past, ${zone}`;
    case "daily":
      return `Every day at ${clockTime(c.hour, c.minute)}, ${zone}`;
    case "weekdays":
      return `Every weekday at ${clockTime(c.hour, c.minute)}, ${zone}`;
    case "weekly":
      return `Every ${dayPhrase(c.days)} at ${clockTime(c.hour, c.minute)}, ${zone}`;
    case "monthly":
      return `On the ${ordinal(c.day)} of each month at ${clockTime(c.hour, c.minute)}, ${zone}`;
    case "custom":
      if (!c.spec) return "No cadence set";
      return customLine(c.spec, zone) ?? `Custom schedule: ${c.spec}, ${zone}`;
  }
}

// customLine states an expression the builder keeps as custom in the words of
// the cadence it is: a descriptor, or one of the builder's own cadences written
// another way (0 0 */1 * * is every day at midnight). It answers null for
// anything else, and the expression itself is never rewritten.
function customLine(spec: string, zone: string): string | null {
  const plain = fromCron(widened(spec));
  return plain.kind === "custom" ? descriptorLine(spec, zone) : describe(plain, zone);
}

// widened writes each field of an expression that names every value it can
// (star over one, or the whole range) as a star. The two day fields narrow each
// other only when one is a star, and add to each other otherwise, so a whole
// range beside a chosen day stays as written: 0 0 1 * 0-6 is every day.
function widened(spec: string): string {
  const fields = spec.trim().split(/\s+/);
  if (fields.length !== 5) return spec;
  const [min, hr, dom, mon, dow] = fields as [string, string, string, string, string];
  const star = (field: string) => field === "*" || field === "*/1" || field === "?";
  const every = (field: string, range: string) => star(field) || field === range;
  const anyDate = star(dom) || (dom === "1-31" && every(dow, "0-6"));
  const anyDay = star(dow) || (dow === "0-6" && every(dom, "1-31"));
  return [
    min,
    every(hr, "0-23") ? "*" : hr,
    anyDate ? "*" : dom,
    every(mon, "1-12") ? "*" : mon,
    anyDay ? "*" : dow,
  ].join(" ");
}

/** describeCron is describe over an expression, for a cadence read back from
 * the server rather than built here. */
export function describeCron(spec: string, timezone: string): string {
  return describe(fromCron(spec), timezone);
}

// clockTime renders an hour and minute the way a clock does, not the way cron
// does.
function clockTime(hour: number, minute: number): string {
  const suffix = hour < 12 ? "AM" : "PM";
  const h12 = hour % 12 === 0 ? 12 : hour % 12;
  return `${h12}:${pad(minute)} ${suffix}`;
}

function pad(n: number): string {
  return n.toString().padStart(2, "0");
}

// dayPhrase lists the chosen days: "Monday", "Monday and Thursday", "Monday,
// Wednesday and Friday".
function dayPhrase(days: number[]): string {
  const names = [...new Set(days)]
    .filter((d) => d >= 0 && d <= 6)
    .sort((a, b) => a - b)
    .map((d) => DAY_NAMES[d]!);
  if (names.length === 0) return "day";
  if (names.length === 1) return names[0]!;
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

// ordinal renders a day of the month as people say it. The 31st exists in seven
// months; the platform's own misfire policy is what handles a month without it,
// and the builder says so rather than pretending otherwise.
function ordinal(n: number): string {
  const rem100 = n % 100;
  if (rem100 >= 11 && rem100 <= 13) return `${n}th`;
  switch (n % 10) {
    case 1:
      return `${n}st`;
    case 2:
      return `${n}nd`;
    case 3:
      return `${n}rd`;
    default:
      return `${n}th`;
  }
}

/** skipsShortMonths reports a monthly cadence on a day some months do not have,
 * which fires in the months that do and simply does not in the months that
 * don't. Saying so is the difference between a schedule somebody trusts and one
 * they quietly stop trusting in February. */
export function skipsShortMonths(c: Cadence): boolean {
  return c.kind === "monthly" && c.day > 28;
}

/**
 * scheduleLine renders an expression as the sentence a listing states it in,
 * always in words (#1405). A raw cron expression belongs in the schedule
 * editor, where somebody is editing one; in a column an owner scans to answer
 * "what is running and when", "0 7 * * 1-5" is not an answer to the question.
 *
 * It states the cadences the builder can express, plus the step forms an agent
 * writes that the builder has no shape for ("every 15 minutes"). Anything left
 * is named as a custom cadence rather than rendered as its expression: the
 * expression is still exactly what the editor opens, and it is one click away.
 */
export function scheduleLine(spec: string, timezone: string): string {
  const zone = timezone.trim() || "UTC";
  const cadence = fromCron(spec);
  if (cadence.kind !== "custom") {
    return describe(cadence, zone);
  }
  if (!cadence.spec) {
    return "No cadence set";
  }
  return (
    stepLine(cadence.spec, zone) ??
    customLine(cadence.spec, zone) ??
    `Custom cadence, ${zone}`
  );
}

// DESCRIPTORS are the fixed @-forms the scheduler's parser accepts, stated in
// the words describe() uses for the same cadence built by hand (#1891).
const DESCRIPTORS: Record<string, string> = {
  "@hourly": "Every hour at 00 minutes past",
  "@daily": "Every day at 12:00 AM",
  "@midnight": "Every day at 12:00 AM",
  "@weekly": "Every Sunday at 12:00 AM",
  "@monthly": "On the 1st of each month at 12:00 AM",
  "@yearly": "Every January 1st at 12:00 AM",
  "@annually": "Every January 1st at 12:00 AM",
};

// EVERY_UNITS names the single-unit durations an @every descriptor is written
// in; a compound one ("1h30m") is stated as written.
const EVERY_UNITS: Record<string, string> = { m: "minute", h: "hour" };

// descriptorLine states an @-descriptor, which agents write and the builder
// has no shape for, or null for anything else.
function descriptorLine(spec: string, zone: string): string | null {
  const fixed = DESCRIPTORS[spec];
  if (fixed) return `${fixed}, ${zone}`;
  const every = spec.match(/^@every\s+(\S+)$/);
  if (!every) return null;
  const single = every[1]!.match(/^(\d+)([mh])$/);
  if (single) {
    return `Every ${plural(Number(single[1]), EVERY_UNITS[single[2]!]!)}, ${zone}`;
  }
  return `Every ${every[1]}, ${zone}`;
}

// stepLine states the step expressions the builder has no shape for, which are
// the ones an agent writes most: a cadence that repeats within the day rather
// than at a time of day. It answers null for everything else, which is what
// keeps this from inventing a sentence about an expression it has not read.
function stepLine(spec: string, zone: string): string | null {
  const fields = spec.split(/\s+/);
  if (fields.length !== 5) return null;
  const [min, hr, dom, mon, dow] = fields as [string, string, string, string, string];
  // A step within the day means every day: a step expression narrowed to
  // particular days or months is a cadence this does not state.
  if (dom !== "*" || mon !== "*" || dow !== "*") return null;

  const everyMinutes = stepValue(min, 59);
  if (everyMinutes !== null && hr === "*") {
    return `Every ${plural(everyMinutes, "minute")}, ${zone}`;
  }
  const everyHours = stepValue(hr, 23);
  const minute = wholeNumber(min, 0, 59);
  if (everyHours !== null && minute !== null) {
    return `Every ${plural(everyHours, "hour")} at ${pad(minute)} minutes past, ${zone}`;
  }
  return null;
}

// stepValue reads cron's "*/N" over a whole field, or null when the field is
// any other form.
function stepValue(field: string, max: number): number | null {
  const step = field.match(/^\*\/(\d{1,2})$/);
  if (!step) return null;
  const n = Number(step[1]);
  return n >= 1 && n <= max ? n : null;
}

// plural renders a count with its unit, dropping the count of one: "every hour"
// rather than "every 1 hours".
function plural(n: number, unit: string): string {
  return n === 1 ? unit : `${n} ${unit}s`;
}

/**
 * ScheduleState is what a schedule is doing, as one fact rather than as a
 * phrase. The editor has a paragraph to say it in and a listing column has a
 * few words, so they render it differently; deciding it here is what keeps
 * them from disagreeing about whether a cadence is going to fire.
 *
 * "Idle" is enabled with nothing due, which is a real state an expression
 * reaches once its last fire has passed. It is named rather than rendered as
 * an empty next fire, which reads as a page that failed to load something.
 */
export type ScheduleState =
  | { kind: "paused" }
  | { kind: "idle" }
  | { kind: "due"; at: string };

/** scheduleState reads a schedule's state off the two fields that decide it. */
export function scheduleState(schedule: {
  enabled: boolean;
  next_run_at?: string;
}): ScheduleState {
  if (!schedule.enabled) return { kind: "paused" };
  if (!schedule.next_run_at) return { kind: "idle" };
  return { kind: "due", at: schedule.next_run_at };
}
