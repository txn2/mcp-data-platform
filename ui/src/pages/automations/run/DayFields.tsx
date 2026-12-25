import type { ReactNode } from "react";

import type { Param } from "@/api/automations/one";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { NumberField } from "@/components/ui/quantity-field";
import { dayNumber, DAY } from "@/lib/scheduleCron";
import { homeZone } from "@/lib/fieldTime";
import { daysBefore, MONTH_BEFORE, nameOf, rangeOf, runDay, sameRange, sayAllowed, sayDay, WEEK_BEFORE, type Range } from "./values";

// A day and a range of days: chosen for one run, or moving with a schedule.

const id = (day: number) => new Date(day * DAY).toISOString().slice(0, 10);
const today = () => dayNumber(Date.now(), homeZone());

export interface OneField {
  param: Param;
  value: unknown;
  onChange: (value: unknown) => void;
  scheduled: boolean;
  error?: string;
}

const Quick = ({ children }: { children: ReactNode }) => <div className="flex flex-wrap items-center gap-x-3">{children}</div>;
const Press = ({ children, onClick }: { children: ReactNode; onClick: () => void }) => <Button type="button" variant="link" className="min-w-11 px-0" onClick={onClick}>{children}</Button>;

const allowedDays = (p: Param) => sayAllowed(p.min, p.max, (v) => sayDay(String(v)), "or later");
const outOf = (p: Param) => (day: string) =>
  (p.min !== undefined && day < String(p.min)) || (p.max !== undefined && day > String(p.max)) ? `${nameOf(p)} can be ${allowedDays(p).replace(/^F/, "f").replace(/^U/, "u")}` : "";

function OneDay({ param: p, value, onChange, error, label, required }: Omit<OneField, "scheduled"> & { label?: string; required?: boolean }) {
  const usual = typeof p.default === "string" ? `If you leave it empty, ${sayDay(p.default)} is used.` : "";
  const help = label ? allowedDays(p) : [p.description, allowedDays(p), !p.required && usual].filter(Boolean).join(" ");
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <DateField label={label ?? nameOf(p)} help={help} required={required ?? p.required} error={error} value={daysBefore(value) === null ? String(value ?? "") : ""} onChange={onChange} check={outOf(p)} />
      <Quick>
        <Press onClick={() => onChange(id(today()))}>Today</Press>
        <Press onClick={() => onChange(id(today() - 1))}>Yesterday</Press>
      </Quick>
    </div>
  );
}

const inAWeek = () => id(today() + 7);

function RunDay({ param: p, value, onChange, error }: Omit<OneField, "scheduled">) {
  const before = daysBefore(value);
  const kind = before === null ? "fixed" : before === 0 ? "run" : "before";
  const example = sayDay(inAWeek());
  const start = { run: runDay(0), before: runDay(1), fixed: "" };
  return (
    <RadioField
      label={nameOf(p)}
      help={p.description}
      required={p.required}
      error={error}
      value={kind}
      onChange={(k) => onChange(start[k])}
      options={[
        { value: "run", label: "The day of the run", help: `For a run on ${example}, this is ${example}.` },
        { value: "before", label: "Some days before the run" },
        { value: "fixed", label: "Always the same day" },
      ]}
      under={{
        before: <NumberField label="Days before the run" required min={1} max={366} unit="days" value={before} onChange={(n) => onChange(runDay(Math.max(1, Math.round(n ?? 1))))} />,
        fixed: <OneDay param={p} value={value} onChange={onChange} label="Day" required={p.required} />,
      }}
    />
  );
}

export const DayField = ({ scheduled, ...field }: OneField) => (scheduled ? <RunDay {...field} /> : <OneDay {...field} />);

function lastMonth(): Range {
  const now = new Date(today() * DAY);
  return { from: new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, 1)).toISOString().slice(0, 10), to: new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 0)).toISOString().slice(0, 10) };
}

function Days({ param: p, value, onChange }: Pick<OneField, "param" | "value" | "onChange">) {
  const range = rangeOf(value);
  const fixed = { from: daysBefore(range.from) === null && !range.from.includes("$") ? range.from : "", to: range.to.includes("$") ? "" : range.to };
  const set = (change: Partial<Range>) => onChange({ ...fixed, ...change });
  const needed = p.required || Boolean(fixed.from || fixed.to);
  const quick: [string, Range][] = [["The last 7 days", { from: id(today() - 6), to: id(today()) }], ["Last month", lastMonth()], ["This year", { from: `${id(today()).slice(0, 4)}-01-01`, to: id(today()) }]];
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <div className="flex flex-wrap gap-x-4 gap-y-2">
        <DateField label="First day" required={needed} value={fixed.from} onChange={(from) => set({ from })} check={outOf(p)} />
        <DateField label="Last day" required={needed} value={fixed.to} onChange={(to) => set({ to })} check={(d) => (fixed.from && d < fixed.from ? "The last day is before the first one." : outOf(p)(d))} />
      </div>
      <Quick>
        {quick.map(([label, r]) => <Press key={label} onClick={() => onChange(r)}>{label}</Press>)}
        {!p.required && (fixed.from || fixed.to) && <Press onClick={() => onChange(undefined)}>Clear</Press>}
      </Quick>
    </div>
  );
}

const usualRange = (p: Param) => (p.default && !p.required ? `If you leave it empty, ${sayDay(rangeOf(p.default).from)} to ${sayDay(rangeOf(p.default).to)} is used.` : "");

export function RangeField({ param: p, value, onChange, scheduled, error }: OneField) {
  const allowed = allowedDays(p);
  if (!scheduled) {
    return (
      <fieldset className="grid min-w-0 gap-1">
        <legend className="mb-1 font-semibold">{nameOf(p)}</legend>
        <p className="text-xs text-muted-foreground empty:hidden">{[p.description, allowed, usualRange(p)].filter(Boolean).join(" ")}</p>
        <Days param={p} value={value} onChange={onChange} />
        {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      </fieldset>
    );
  }
  const range = rangeOf(value);
  const kind = sameRange(range, WEEK_BEFORE) ? "week" : sameRange(range, MONTH_BEFORE) ? "month" : "fixed";
  const start = { week: WEEK_BEFORE, month: MONTH_BEFORE, fixed: undefined };
  return (
    <RadioField
      label={nameOf(p)}
      help={[p.description, allowed].filter(Boolean).join(" ")}
      required={p.required}
      error={error}
      value={kind}
      onChange={(k) => onChange(start[k])}
      options={[{ value: "week", label: "The 7 days before the run" }, { value: "month", label: "The month before the run" }, { value: "fixed", label: "Always the same days" }]}
      under={{ fixed: <Days param={p} value={value} onChange={onChange} /> }}
    />
  );
}
