import * as React from "react";

import { afterPress } from "@/lib/afterPress";
import { homeZone, momentOf, sayMoment, wallTime, zoneName, type Moment } from "@/lib/fieldTime";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Field, boxClass, useField, type ControlProps, type FieldProps } from "./field";

interface DateProps extends FieldProps {
  /** "" while nothing whole is chosen. */
  value: string;
  onChange: (value: string) => void;
}

const goodYear = (v: string) => v >= "1900" && v < "2200";
const YEAR = "needs a year with four digits, such as 2027.";

/** The box itself. A browser gives "" for a date that is only partly typed and
 * says so apart, so what is half typed is told to the field. */
function DateBox({ control, value, onChange, onHalf, half, leave, clearable, ...input }: {
  control: ControlProps;
  value: string;
  onChange: (value: string) => void;
  half: boolean;
  onHalf: (half: boolean) => void;
  leave: () => void;
  clearable: boolean;
  type: "date" | "datetime-local";
  max: string;
  min?: string;
  className: string;
}) {
  const box = React.useRef<HTMLInputElement>(null);
  const clear = () => {
    // A half-typed date is not in the value, so the box is emptied itself.
    if (box.current) box.current.value = "";
    onHalf(false);
    onChange("");
    box.current?.focus();
  };
  return (
    <div className="flex min-w-0 items-center gap-2">
      <input
        {...control}
        {...input}
        ref={box}
        value={value}
        onChange={(e) => {
          onHalf(e.target.validity.badInput);
          onChange(e.target.value);
        }}
        onBlur={(e) => {
          onHalf(e.target.validity.badInput);
          afterPress(leave);
        }}
      />
      {clearable && (value !== "" || half) && <Button type="button" variant="link" onClick={clear}>Clear</Button>}
    </div>
  );
}

/** A day. */
export function DateField({ value, onChange, check, ...field }: DateProps & { check?: (value: string) => string }) {
  const [half, setHalf] = React.useState(false);
  const { id, message, control, leave } = useField({
    ...field,
    blank: value === "" && !half,
    missing: "Select a date.",
    check: () => {
      if (half) return `Complete the date${field.required ? "" : ", or clear it"}.`;
      return goodYear(value) ? (check?.(value) ?? "") : `${field.label} ${YEAR}`;
    },
  });
  return (
    <Field {...field} id={id} message={message}>
      <DateBox control={control} value={value} onChange={onChange} half={half} onHalf={setHalf} leave={leave} clearable={!field.required && !field.reason} type="date" max="2199-12-31" className={cn(boxClass, "max-w-50")} />
    </Field>
  );
}

function checkMoment(label: string, moment: Moment, zone: string, when: "past" | "future" | undefined, now: Date): string {
  const time = `${now.toLocaleString("en-US", { timeZone: zone, weekday: "short", hour: "numeric", minute: "2-digit" })} in ${zoneName(zone)}`;
  if (moment.skipped) return `This time does not exist in ${zoneName(zone)}, because of daylight saving time. Select a time one hour later.`;
  if (when === "past" && moment.at > now) return `${label} has to be in the past. The current time is ${time}.`;
  if (when === "future" && moment.at < now) return `${label} has to be in the future. The current time is ${time}.`;
  return "";
}

/** A date and a time on the clock of a time zone, which is always named. */
export function DateTimeField({ value, onChange, zone = homeZone(), when, now = () => new Date(), ...field }: DateProps & {
  zone?: string;
  /** The moment has to lie behind or ahead of now. */
  when?: "past" | "future";
  now?: () => Date;
}) {
  const [half, setHalf] = React.useState(false);
  const moment = momentOf(value, zone);
  const right = moment !== null && goodYear(value);
  const check = () => {
    if (half) return `Complete the date and time${field.required ? "" : ", or clear it"}.`;
    return right ? checkMoment(field.label, moment, zone, when, now()) : `${field.label} ${YEAR}`;
  };
  const { id, message, control, leave } = useField({ ...field, blank: value === "" && !half, missing: "Select a date and time.", check });
  const note = right && !moment.skipped ? sayMoment(moment, zone) : undefined;
  return (
    <Field {...field} id={id} message={message} note={note}>
      <DateBox control={control} value={value} onChange={onChange} half={half} onHalf={setHalf} leave={leave} clearable={!field.required && !field.reason} type="datetime-local" max="2199-12-31T23:59" min={when === "future" ? wallTime(now(), zone) : undefined} className={cn(boxClass, "max-w-65")} />
    </Field>
  );
}
