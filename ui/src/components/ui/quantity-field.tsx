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
  /** What an empty box means, where that is a choice: "Off", "Any number". */
  empty?: string;
  /** What is wrong with a number that is within its limits, or "". */
  also?: (value: number) => string;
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

/** An empty box that means something is not called optional: the box says what it means. */
const framed = <P extends FieldProps>(field: P, empty: string | undefined): P => (empty === undefined ? field : { ...field, required: true });

interface CountProps extends NumberProps {
  unit?: string;
  /** For a narrow place with a long unit. */
  unitBelow?: boolean;
  /** Stands over the box in place of the label, where the group around it says the rest. */
  short?: string;
  decimals?: boolean;
  /** It names something rather than counts it, such as a port: 2525, never 2,525. */
  plain?: boolean;
}

/** What is wrong with a number as it was typed, or "". */
function numberProblem(text: string, { label, min, max, example, also, unit, decimals }: CountProps, show: (n: number) => string): string {
  const n = parseNumber(text);
  const least = min ?? 1;
  if (Number.isNaN(n)) return `${label} has to be a number, such as ${example ?? show(least)}.`;
  if (!decimals && n % 1 !== 0) return `${label} has to be a whole number, such as ${show(Math.max(least, Math.round(n)))}.`;
  if (outside(n, { min, max })) return `${label} can be ${sayLimits({ min, max }, show)}${unit ? ` ${unit}` : ""}.`;
  return also?.(n) ?? "";
}

/** A number, with what it counts beside it. */
export function NumberField(props: CountProps) {
  const { value, onChange, min: _min, max: _max, example, empty, also: _also, unit, unitBelow, short, decimals: _decimals, plain, ...field } = props;
  const show = plain ? String : showNumber;
  const read = (t: string) => { const n = parseNumber(t); return Number.isNaN(n) ? null : n; };
  const [text, setText, known] = useTyped(value, show, read);
  const { id, message, control, leave } = useField({ ...field, blank: text.trim() === "", missing: `Enter a number${example ? `, such as ${example}` : ""}.`, check: () => numberProblem(text, props, show) });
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
    <Field {...framed(field, empty)} label={short ?? field.label} id={id} message={message} note={unitBelow ? unit : undefined}>
      <div className="flex min-w-0 items-center gap-2">
        <input
          {...control}
          aria-label={short && field.label}
          inputMode="decimal"
          autoComplete="off"
          placeholder={empty}
          className={cn(boxClass, unitBelow ? "max-w-40" : "w-32 shrink-0")}
          value={text}
          onChange={(e) => set(e.target.value)}
          onBlur={() => afterPress(tidy)}
        />
        {unit && !unitBelow && <span>{unit}</span>}
      </div>
    </Field>
  );
}

function QuantityField({ value, onChange, min, max, example, empty, also, units, too, ...field }: NumberProps & { units: Unit[]; too: string }) {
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
    if (!outside(total, { min, max })) return also?.(total) ?? "";
    const why = max !== undefined && total > max ? ` ${text} ${unitName(unit, total / unit.size)} is too ${too}.` : ` Try ${say(min!)}.`;
    return `${field.label} can be ${sayLimits({ min, max }, say)}.${why}`;
  };
  const { id, message, control, leave } = useField({ ...field, blank: text.trim() === "", missing: `Enter ${too === "long" ? "a duration" : "a size"}, such as ${eg}.`, check });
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
    <Field {...framed(field, empty)} id={id} message={message} note={better ? `Equals ${say(total)}.` : undefined}>
      <div className="flex min-w-0 items-center gap-2">
        <input
          {...control}
          autoComplete="off"
          placeholder={empty}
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
export function SizeField({ units, ...props }: NumberProps & { units?: ("KB" | "MB" | "GB" | "TB")[] }) {
  return <QuantityField {...props} units={only(SIZE, units)} too="large" />;
}

