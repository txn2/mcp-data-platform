import * as React from "react";

import { afterPress } from "@/lib/afterPress";
import {
  DURATION, SIZE, bestUnit, outside, parseNumber, readQuantity, sayLimits, sayQuantity, showNumber, unitName,
  type Limits, type Unit,
} from "@/lib/quantity";
import { cn } from "@/lib/utils";
import { Field, boxClass, useField, type FieldProps } from "./field";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";

interface NumberProps extends FieldProps, Limits {
  /** Null while the box is empty or holds something that is not a number. */
  value: number | null;
  onChange: (value: number | null) => void;
  example?: string;
}

/** What was typed, kept beside the number it stands for: "1," is on its way to
 * "1,5" and must not be rewritten. A value set from outside replaces it. */
function useTyped(value: number | null, show: (n: number) => string, read: (text: string) => number | null) {
  const [text, setText] = React.useState(value === null ? "" : show(value));
  const known = React.useRef(value);
  if (known.current !== value) {
    known.current = value;
    if (read(text) !== value) setText(value === null ? "" : show(value));
  }
  return [text, setText, known] as const;
}

/** A number, with what it counts beside it. */
export function NumberField({ value, onChange, min, max, example, unit, decimals = false, plain = false, ...field }: NumberProps & {
  unit?: string;
  decimals?: boolean;
  /** It names something rather than counts it, such as a port: 2525, never 2,525. */
  plain?: boolean;
}) {
  const show = plain ? String : showNumber;
  const read = (t: string) => { const n = parseNumber(t); return Number.isNaN(n) ? null : n; };
  const [text, setText, known] = useTyped(value, show, read);
  const check = () => {
    const n = parseNumber(text);
    if (Number.isNaN(n)) return `${field.label} has to be a number, such as ${example ?? show(min ?? 1)}.`;
    if (!decimals && n % 1 !== 0) return `${field.label} has to be a whole number, such as ${show(Math.max(min ?? 1, Math.round(n)))}.`;
    return outside(n, { min, max }) ? `${field.label} can be ${sayLimits({ min, max }, show)}${unit ? ` ${unit}` : ""}.` : "";
  };
  const { id, message, control, leave } = useField({ ...field, blank: text.trim() === "", missing: `Type a number${example ? `, such as ${example}` : ""}.`, check });
  const tidy = () => {
    const n = read(text);
    if (n !== null && parseNumber(show(n)) === n) setText(show(n));
    leave();
  };
  const set = (t: string) => {
    setText(t);
    known.current = read(t);
    onChange(known.current);
  };
  return (
    <Field {...field} id={id} message={message}>
      <div className="flex min-w-0 items-center gap-2">
        <input
          {...control}
          inputMode="decimal"
          autoComplete="off"
          className={cn(boxClass, "w-32 shrink-0")}
          value={text}
          onChange={(e) => set(e.target.value)}
          onBlur={() => afterPress(tidy)}
        />
        {unit && <span>{unit}</span>}
      </div>
    </Field>
  );
}

function QuantityField({ value, onChange, min, max, example, units, too, ...field }: NumberProps & { units: Unit[]; too: string }) {
  const [unit, setUnit] = React.useState(() => bestUnit(value ?? 0, units));
  const [text, setText] = React.useState(value === null ? "" : showNumber(value / unit.size));
  const known = React.useRef(value);
  const place = (total: number) => {
    const u = bestUnit(total, units);
    setUnit(u);
    setText(showNumber(total / u.size));
  };
  if (known.current !== value) {
    known.current = value;
    if (value === null) setText("");
    else place(value);
  }
  const say = (n: number) => sayQuantity(n, units);
  const tell = (total: number | null) => {
    known.current = total;
    onChange(total);
  };
  const totalOf = (t: string, u: Unit) => { const n = parseNumber(t); return Number.isNaN(n) ? null : n * u.size; };
  const total = totalOf(text, unit);
  const eg = example ?? say(min ?? units[0]!.size);
  const check = () => {
    if (total === null) return `${field.label} has to be a number and a unit, such as ${eg}.`;
    if (!outside(total, { min, max })) return "";
    const why = max !== undefined && total > max ? ` ${text} ${unitName(unit, total / unit.size)} is too ${too}.` : ` Try ${say(min!)}.`;
    return `${field.label} can be ${sayLimits({ min, max }, say)}.${why}`;
  };
  const { id, message, control, leave } = useField({ ...field, blank: text.trim() === "", missing: `Type ${too === "long" ? "how long" : "a size"}, such as ${eg}.`, check });
  const tidy = () => {
    const pasted = readQuantity(text, units);
    if (pasted !== null) {
      place(pasted);
      tell(pasted);
    } else if (total !== null) setText(showNumber(parseNumber(text)));
    leave();
  };
  const better = total !== null && !outside(total, { min, max }) && bestUnit(total, units).id !== unit.id;
  return (
    <Field {...field} id={id} message={message} note={better ? `That is ${say(total)}.` : undefined}>
      <div className="flex min-w-0 items-center gap-2">
        <input
          {...control}
          autoComplete="off"
          className={cn(boxClass, "w-32 shrink-0")}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            tell(totalOf(e.target.value, unit));
          }}
          onBlur={() => afterPress(tidy)}
        />
        <Select
          value={unit.id}
          disabled={control.disabled}
          onValueChange={(next) => {
            const u = units.find((x) => x.id === next)!;
            setUnit(u);
            tell(totalOf(text, u));
          }}
        >
          <SelectTrigger aria-label={`${field.label}, unit`} className="min-w-27"><SelectValue /></SelectTrigger>
          <SelectContent>
            {units.map((u) => <SelectItem key={u.id} value={u.id}>{unitName(u, parseNumber(text))}</SelectItem>)}
          </SelectContent>
        </Select>
      </div>
    </Field>
  );
}

const only = (all: Unit[], ids?: string[]) => (ids ? all.filter((u) => ids.includes(u.id)) : all);

/** How long, held in seconds. */
export function DurationField({ units, ...props }: NumberProps & { units?: ("s" | "m" | "h" | "d" | "w")[] }) {
  return <QuantityField {...props} units={only(DURATION, units)} too="long" />;
}

/** How large, held in bytes. */
export function SizeField({ units, ...props }: NumberProps & { units?: ("KB" | "MB" | "GB")[] }) {
  return <QuantityField {...props} units={only(SIZE, units)} too="large" />;
}

