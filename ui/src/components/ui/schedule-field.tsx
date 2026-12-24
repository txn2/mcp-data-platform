import * as React from "react";

import type { CronOptions } from "@/lib/scheduleCron";
import {
  choiceOf, cronOf, HOUR_STEPS, MINUTE_STEPS, monthsWithout, withKind,
  type ChosenCron, type MonthRhythm, type ScheduleChoice, type ScheduleKind,
} from "@/lib/scheduleChoice";
import { useHere } from "@/lib/scheduleHere";
import { listed, ordinal, type Here } from "@/lib/scheduleWords";
import { Button } from "./button";
import { ListField, SegmentField } from "./choice-field";
import { ScheduleAnswer } from "./schedule-answer";
import { DaysPart, TimesPart, type PartProps } from "./schedule-parts";
import { TextField } from "./text-field";

const KINDS: { value: ScheduleKind; label: string }[] = [
  { value: "minutes", label: "Minutes" },
  { value: "hours", label: "Hours" },
  { value: "days", label: "Days" },
  { value: "months", label: "Months" },
  { value: "cron", label: "Cron" },
];

const RHYTHMS: { value: MonthRhythm; label: string }[] = [
  { value: "1", label: "Every month" },
  { value: "3", label: "Every 3 months, from January" },
  { value: "6", label: "January and July" },
];

const EXAMPLES = [
  { label: "Every 10 minutes from 9 to 5", cron: "*/10 9-16 * * *" },
  { label: "The first week of a month at 6:30", cron: "30 6 1-7 * *" },
  { label: "The 1st and the 15th at 8:00", cron: "0 8 1,15 * *" },
];

function HoursPart({ choice, onChange, problem }: PartProps) {
  return (
    <div className="flex flex-wrap gap-x-6 gap-y-3.5">
      <ListField
        label="Every"
        required
        className="w-40"
        value={String(choice.everyHours)}
        onChange={(v) => onChange({ everyHours: Number(v) })}
        options={HOUR_STEPS.map((n) => ({ value: String(n), label: n === 1 ? "hour" : `${n} hours` }))}
      />
      <TextField label="Minutes past the hour" required help="0 is on the hour." className="w-48" value={choice.minute} check={() => problem} onChange={(minute) => onChange({ minute })} />
    </div>
  );
}

function MonthsPart({ choice, onChange, lastDay }: PartProps & CronOptions) {
  const without = monthsWithout(choice.date, choice.months);
  const dates = Array.from({ length: 31 }, (_, i) => ({ value: String(i + 1), label: `The ${ordinal(i + 1)}` }));
  return (
    <>
      <div className="flex flex-wrap gap-x-6 gap-y-3.5">
        <ListField
          label="Day"
          required
          className="w-40"
          value={String(choice.date)}
          onChange={(v) => onChange({ date: v === "last" ? "last" : Number(v) })}
          options={lastDay ? [{ value: "last", label: "The last day" }, ...dates] : dates}
        />
        <ListField label="Which months" required className="w-64" value={choice.months} onChange={(months) => onChange({ months })} options={RHYTHMS} />
      </div>
      {without.length > 0 && (
        <p className="text-xs text-muted-foreground">
          {listed(without)} {without.length > 1 ? "have" : "has"} no {ordinal(Number(choice.date))}{choice.date === 29 && " in most years"}, so it does not run then.
          {lastDay && <> <Button type="button" variant="link" className="px-0" onClick={() => onChange({ date: "last" })}>Use the last day instead</Button></>}
        </p>
      )}
    </>
  );
}

function CronPart({ choice, onChange, problem }: PartProps) {
  return (
    <>
      <TextField
        label="Cron expression"
        required
        code
        help="For people who know this format: minute, hour, day of the month, month, day of the week."
        value={choice.cron}
        check={() => problem}
        onChange={(cron) => onChange({ cron })}
      />
      <div>
        <div className="text-xs text-muted-foreground">Examples:</div>
        <div className="grid justify-items-start">
          {EXAMPLES.map((e) => <Button key={e.cron} type="button" variant="link" wrap className="px-0" onClick={() => onChange({ cron: e.cron })}>{e.label}</Button>)}
        </div>
      </div>
    </>
  );
}

function Parts({ now, ...part }: Omit<PartProps, "problem"> & CronOptions & { now: ChosenCron }) {
  const { choice, onChange } = part;
  const wrong = (name: string) => ("error" in now && now.part === name ? now.error : "");
  const times = <TimesPart {...part} problem={wrong("times")} wrongAt={"error" in now ? (now.index ?? 0) : 0} />;
  switch (choice.kind) {
    case "minutes":
      return (
        <ListField
          label="Every"
          required
          className="w-40"
          value={String(choice.everyMinutes)}
          onChange={(v) => onChange({ everyMinutes: Number(v) })}
          options={MINUTE_STEPS.map((n) => ({ value: String(n), label: `${n} minutes` }))}
        />
      );
    case "hours":
      return <HoursPart {...part} problem={wrong("minute")} />;
    case "days":
      return <><DaysPart {...part} problem={wrong("days")} />{times}</>;
    case "months":
      return <><MonthsPart {...part} problem="" />{times}</>;
    case "cron":
      return <CronPart {...part} problem={wrong("cron")} />;
  }
}

export interface ScheduleFieldProps extends CronOptions {
  /** The expression, or "" while what is chosen is not one yet. */
  value: string;
  onChange: (cron: string) => void;
  /** The zone its times are read in, and the field that chooses it. */
  zone: string;
  zoneField: React.ReactNode;
  /** The last day it runs, such as 2027-06-30, when the form has one. */
  ends?: string;
  /** What it belongs to is turned off. */
  off?: boolean;
  here?: Here;
}

/** When something runs again and again, chosen in ordinary words or typed as an
 * expression, with the next runs beside it before anything is saved. */
export function ScheduleField({ value, onChange, zone, zoneField, ends, off, here: given, lastDay }: ScheduleFieldProps) {
  const here = useHere(given);
  const options = { lastDay };
  const [choice, setChoice] = React.useState(() => choiceOf(value, options));
  // The page may put another schedule in its place, which is then shown.
  const [sent, setSent] = React.useState(value);
  if (value !== sent) {
    setSent(value);
    setChoice(choiceOf(value, options));
  }
  const now = cronOf(choice, options);
  const take = (next: ScheduleChoice) => {
    const result = cronOf(next, options);
    const cron = "cron" in result ? result.cron : "";
    setChoice(next);
    setSent(cron);
    if (cron !== value) onChange(cron);
  };
  return (
    <div className="@container min-w-0">
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 @3xl:grid-cols-[minmax(0,1fr)_minmax(280px,340px)]">
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3.5">
          <SegmentField label="How often" required value={choice.kind} onChange={(kind) => take(withKind(choice, kind, options))} options={KINDS} />
          <Parts choice={choice} now={now} lastDay={lastDay} onChange={(change) => take({ ...choice, ...change })} />
          {zoneField}
        </div>
        <ScheduleAnswer
          cron={"cron" in now ? now.cron : ""}
          problem={"error" in now ? now.error : ""}
          zone={zone}
          here={here}
          ends={ends}
          off={off}
          lastDay={lastDay}
          showCron={choice.kind !== "cron" && !(choice.kind === "months" && choice.date === "last")}
        />
      </div>
    </div>
  );
}
