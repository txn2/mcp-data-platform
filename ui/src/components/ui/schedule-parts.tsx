import * as React from "react";
import { Plus, X } from "lucide-react";

import { afterPress } from "@/lib/afterPress";
import { useFocusAfter } from "@/lib/boardFocus";
import { DAY_NAMES } from "@/lib/scheduleCron";
import { MAX_TIMES, readTime, type ScheduleChoice } from "@/lib/scheduleChoice";
import { timeText } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { boxClass, Field, useField } from "./field";

export interface PartProps {
  choice: ScheduleChoice;
  onChange: (change: Partial<ScheduleChoice>) => void;
  /** What is wrong with this part, or "". */
  problem: string;
}

const EVERY_DAY = [0, 1, 2, 3, 4, 5, 6];
const WORK_DAYS = [1, 2, 3, 4, 5];
/** Monday first, as a week is written. */
const SHOWN = [1, 2, 3, 4, 5, 6, 0];

/** The days of the week it runs on. */
export function DaysPart({ choice: { days }, onChange, problem }: PartProps) {
  const { id, message, control, leave } = useField({ label: "Days", required: true, blank: false, missing: "", check: () => problem });
  const flip = (day: number) => onChange({ days: days.includes(day) ? days.filter((d) => d !== day) : [...days, day].sort((a, b) => a - b) });
  return (
    <Field id={id} label="Days" required message={message} group>
      <div role="group" aria-labelledby={`${id}-label`} aria-describedby={control["aria-describedby"]} className="grid grid-cols-[repeat(auto-fill,44px)] gap-0.5 md:grid-cols-[repeat(auto-fill,46px)] md:gap-1.5" onBlur={leave}>
        {SHOWN.map((day, i) => (
          <Button
            key={day}
            id={i === 0 ? id : undefined}
            type="button"
            variant="outline"
            aria-pressed={days.includes(day)}
            className="min-w-0 px-0 aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:font-semibold aria-pressed:text-link"
            onClick={() => flip(day)}
          >
            <span aria-hidden>{DAY_NAMES[day]!.slice(0, 3)}</span><span className="sr-only">{DAY_NAMES[day]}</span>
          </Button>
        ))}
      </div>
      <div className="flex gap-2">
        <Button type="button" variant="ghost" className="px-2 text-link" onClick={() => onChange({ days: EVERY_DAY })}>Every day</Button>
        <Button type="button" variant="ghost" className="px-2 text-link" onClick={() => onChange({ days: WORK_DAYS })}>Weekdays</Button>
      </div>
    </Field>
  );
}

/** Four hours after the last one, which is seldom right but always a time. */
function another(times: string[]): string {
  const last = readTime(times[times.length - 1] ?? "");
  return last ? timeText((last[0] + 4) % 24, last[1]) : "";
}

/** The times of a day, typed the way a person writes them. */
export function TimesPart({ choice: { times }, onChange, problem, wrongAt }: PartProps & { wrongAt: number }) {
  const label = times.length > 1 ? "Times" : "Time";
  const { id, message, control, leave } = useField({ label, required: true, blank: false, missing: "", check: () => problem });
  const box = React.useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const set = (i: number, text: string) => onChange({ times: times.map((t, j) => (j === i ? text : t)) });
  const remove = (i: number) => {
    onChange({ times: times.filter((_, j) => j !== i) });
    focus(`time-${Math.max(0, i - 1)}`);
  };
  const add = () => {
    onChange({ times: [...times, another(times)] });
    focus(`time-${times.length}`);
  };
  return (
    <Field id={id} label={label} required message={message} group>
      <div ref={box} className="flex flex-wrap items-center gap-2">
        {times.map((time, i) => {
          const wrong = i === Math.max(0, wrongAt);
          return (
            <span key={i} className="inline-flex items-center gap-0.5">
              <input
                id={wrong ? id : undefined}
                data-focus={`time-${i}`}
                className={cn(boxClass, "w-30 md:w-27")}
                value={time}
                maxLength={12}
                autoComplete="off"
                aria-label={times.length > 1 ? `Time ${i + 1}` : "Time"}
                aria-describedby={wrong ? control["aria-describedby"] : undefined}
                aria-invalid={wrong ? control["aria-invalid"] : undefined}
                onChange={(e) => set(i, e.target.value)}
                onBlur={() => afterPress(leave)}
              />
              {times.length > 1 && <IconButton label={`Take out ${time || `time ${i + 1}`}`} onClick={() => remove(i)}><X aria-hidden /></IconButton>}
            </span>
          );
        })}
        {times.length < MAX_TIMES && <Button type="button" variant="ghost" onClick={add}><Plus aria-hidden />Add a time</Button>}
      </div>
    </Field>
  );
}
