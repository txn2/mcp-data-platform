import * as React from "react";

import { cn } from "@/lib/utils";
import { Field, useField, type FieldProps } from "./field";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";

export interface Option<V extends string = string> {
  value: V;
  label: string;
  help?: React.ReactNode;
  /** Why this one cannot be chosen now. */
  reason?: string;
  /** Of choices that are ticked: at the end of its line, such as how many there are of it. */
  end?: React.ReactNode;
}

const tick = "mt-0.5 size-4 shrink-0 cursor-pointer accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring disabled:cursor-default";
const line = "flex min-h-11 cursor-pointer items-start gap-2 py-3 has-disabled:cursor-default has-disabled:text-muted-foreground md:min-h-0 md:py-1";
const none = () => "";

function Words({ label, help, strong }: { label: React.ReactNode; help?: React.ReactNode; strong?: boolean }) {
  return (
    <span className="min-w-0 break-words">
      <span className={strong ? "font-semibold" : undefined}>{label}</span>
      {help && <span className="block text-xs text-muted-foreground">{help}</span>}
    </span>
  );
}

/** One thing to say yes to, saved with the rest of its form. */
export function CheckField({ label, help, reason, error, needed, value, onChange, className }: Omit<FieldProps, "required"> & {
  value: boolean;
  onChange: (value: boolean) => void;
  /** Where nothing goes on without it: what to say while it is not ticked. */
  needed?: string;
}) {
  const { control, message, id } = useField({ label, help, reason, error, required: Boolean(needed), blank: !value, missing: needed ?? "", check: none });
  return (
    <div data-slot="field" className={className}>
      <label className={line}>
        <input {...control} type="checkbox" className={tick} checked={value} onChange={(e) => onChange(e.target.checked)} />
        <span className="min-w-0 break-words">
          <span className="font-semibold">{label}</span>
          {help && <span id={`${id}-help`} className="block text-xs text-muted-foreground">{help}</span>}
          {reason && <span id={`${id}-reason`} className="block text-xs text-muted-foreground">{reason}</span>}
        </span>
      </label>
      {message && <div id={`${id}-error`} role="alert" className="text-xs text-destructive">{message}</div>}
    </div>
  );
}

/** Any number of a few choices. */
export function ChecksField<V extends string>({ value, onChange, options, ...field }: FieldProps & {
  value: V[];
  onChange: (value: V[]) => void;
  options: Option<V>[];
}) {
  const { id, message, control } = useField({ ...field, blank: value.length === 0, missing: "Select at least one option.", check: none });
  const { id: first, disabled, ...described } = control;
  // Kept in the order the choices are listed, not the order they were ticked.
  const flip = (v: V, on: boolean) => onChange(options.map((o) => o.value).filter((x) => (x === v ? on : value.includes(x))));
  return (
    <Field {...field} id={id} message={message} group>
      <div role="group" aria-labelledby={`${id}-label`} aria-describedby={described["aria-describedby"]}>
        {options.map((o, i) => (
          <label key={o.value} className={line}>
            <input
              type="checkbox"
              id={i === 0 ? first : undefined}
              className={tick}
              disabled={disabled || Boolean(o.reason)}
              checked={value.includes(o.value)}
              onChange={(e) => flip(o.value, e.target.checked)}
            />
            <Words label={o.label} help={o.reason ?? o.help} />
            {o.end !== undefined && <span className="ml-auto shrink-0 text-muted-foreground tabular-nums">{o.end}</span>}
          </label>
        ))}
      </div>
    </Field>
  );
}

/** One of a few choices, each with what it means. A choice may open fields of
 * its own under it. */
export function RadioField<V extends string>({ value, onChange, options, under, check, beside, plain = false, ...field }: FieldProps & {
  value: V | null;
  onChange: (value: V) => void;
  options: Option<V>[];
  under?: Partial<Record<V, React.ReactNode>>;
  /** What is wrong with the choice beside the rest of the form, or "". Said at once. */
  check?: (value: V) => string;
  /** The options stand beside each other where their card has room for two. */
  beside?: boolean;
  /** Without a frame around each, for a narrow place. */
  plain?: boolean;
}) {
  const wrong = value === null || !check ? "" : check(value);
  const { id, message, control } = useField({ ...field, error: wrong || field.error, blank: value === null, missing: "Select an option.", check: () => wrong });
  const name = React.useId();
  const at = options.findIndex((o) => o.value === value);
  return (
    <Field {...field} id={id} message={message} group>
      <div role="radiogroup" aria-labelledby={`${id}-label`} aria-describedby={control["aria-describedby"]} aria-required={control["aria-required"]} className={cn("grid grid-cols-[minmax(0,1fr)]", !plain && "gap-1", beside && "items-start @xl:grid-cols-2 @xl:gap-2")}>
        {options.map((o, i) => {
          const on = o.value === value;
          return (
            <div key={o.value} className={cn("min-w-0", !plain && "rounded-md border bg-card px-3 md:py-1", !plain && on && "border-primary")}>
              <label className={line}>
                <input
                  type="radio"
                  name={name}
                  id={i === Math.max(at, 0) ? id : undefined}
                  className={tick}
                  disabled={control.disabled || Boolean(o.reason)}
                  checked={on}
                  onChange={() => onChange(o.value)}
                />
                <Words label={o.label} help={o.reason ?? o.help} strong={!plain} />
              </label>
              {on && under?.[o.value] && <div className="pb-3 pl-6">{under[o.value]}</div>}
            </div>
          );
        })}
      </div>
    </Field>
  );
}

/** One choice without its words, for a cell of a table whose row and column say what it is. */
export function RadioMark({ label, name, checked, disabled, onChoose }: {
  /** The row and the column: "Shares: Once a day". */
  label: string;
  /** The same for every choice of the row. */
  name: string;
  checked: boolean;
  disabled?: boolean;
  onChoose: () => void;
}) {
  return (
    <label className="grid min-h-11 cursor-pointer place-items-center has-disabled:cursor-default md:min-h-9">
      <input type="radio" name={name} aria-label={label} className={cn(tick, "mt-0")} checked={checked} disabled={disabled} onChange={onChoose} />
    </label>
  );
}

/** One of two or three short choices, side by side. */
export function SegmentField<V extends string>({ value, onChange, options, ...field }: FieldProps & {
  value: V;
  onChange: (value: V) => void;
  options: { value: V; label: string }[];
}) {
  const { id, message, control } = useField({ ...field, blank: false, missing: "", check: none });
  const name = React.useId();
  return (
    <Field {...field} id={id} message={message} group>
      <div role="radiogroup" aria-labelledby={`${id}-label`} aria-describedby={control["aria-describedby"]} className="relative flex w-fit max-w-full overflow-x-auto overflow-y-hidden rounded-md border border-input">
        {options.map((o) => (
          <label key={o.value} className="flex min-h-control min-w-11 cursor-pointer items-center justify-center border-l border-l-border bg-card px-3 py-0.5 text-center leading-tight max-md:px-2 first:border-l-0 has-checked:bg-selected has-checked:font-medium has-checked:text-link has-focus-visible:outline-2 has-focus-visible:outline-solid has-focus-visible:-outline-offset-2 has-focus-visible:outline-ring has-disabled:cursor-default has-disabled:opacity-55">
            <input type="radio" name={name} id={o.value === value ? id : undefined} className="sr-only" disabled={control.disabled} checked={o.value === value} onChange={() => onChange(o.value)} />
            {o.label}
          </label>
        ))}
      </div>
    </Field>
  );
}

/** One of a few choices that are told apart by how they look, each with a small drawing of it. */
export function TilesField<V extends string>({ value, onChange, options, ...field }: FieldProps & {
  value: V;
  onChange: (value: V) => void;
  options: { value: V; label: string; drawing: React.ReactNode }[];
}) {
  const { id, message, control } = useField({ ...field, blank: false, missing: "", check: none });
  const name = React.useId();
  return (
    <Field {...field} id={id} message={message} group>
      <div role="radiogroup" aria-labelledby={`${id}-label`} aria-describedby={control["aria-describedby"]} className="flex flex-wrap gap-2">
        {options.map((o) => (
          <label key={o.value} className="grid min-w-22 cursor-pointer justify-items-center gap-1 rounded-md border border-input bg-card px-2.5 py-2 text-muted-foreground has-checked:border-primary has-checked:bg-selected has-checked:text-link has-focus-visible:outline-2 has-focus-visible:outline-offset-1 has-focus-visible:outline-ring has-focus-visible:outline-solid max-md:min-w-0 max-md:flex-1 max-md:px-1">
            <input type="radio" name={name} id={o.value === value ? id : undefined} className="sr-only" disabled={control.disabled} checked={o.value === value} onChange={() => onChange(o.value)} />
            <span aria-hidden>{o.drawing}</span>
            <span className="text-foreground">{o.label}</span>
          </label>
        ))}
      </div>
    </Field>
  );
}

/** One of a fixed list too long to lay out. What the platform holds many of, such
 * as people or connections, is a picker. */
export function ListField<V extends string>({ value, onChange, options, placeholder = "Select", ...field }: FieldProps & {
  value: V | null;
  onChange: (value: V) => void;
  options: Option<V>[];
  placeholder?: string;
}) {
  const { id, message, control } = useField({ ...field, blank: value === null, missing: "Select an option.", check: none });
  return (
    <Field {...field} id={id} message={message}>
      <Select value={value ?? ""} onValueChange={(v) => onChange(v as V)} disabled={control.disabled}>
        <SelectTrigger {...control} aria-labelledby={`${id}-label ${id}`} className="w-full"><SelectValue placeholder={placeholder} /></SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o.value} value={o.value} disabled={Boolean(o.reason)}>{o.label}</SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  );
}

/** Something that is on or off and takes effect at once. In a form with a Save
 * button, use CheckField. */
export function SwitchField({ label, help, reason, error, value, onChange, busy, alone, className }: Omit<FieldProps, "required"> & {
  value: boolean;
  onChange: (value: boolean) => void;
  /** The change is on its way. `value` is what was asked for. */
  busy?: boolean;
  /** Only the switch is drawn: it stands in a row that already names it. */
  alone?: boolean;
}) {
  const { id, message, control } = useField({ label, help, reason, error, blank: false, missing: "", check: none });
  const word = busy ? (value ? "Turning on…" : "Turning off…") : value ? "On" : "Off";
  return (
    <div data-slot="field" className={cn("grid gap-1", className)}>
      <div className="flex items-center gap-3">
        <div className={alone ? "sr-only" : "min-w-0 flex-1"}>
          <span id={`${id}-label`} className="font-semibold">{label}</span>
          {help && <div id={`${id}-help`} className="text-xs text-muted-foreground">{help}</div>}
          {reason && <div id={`${id}-reason`} className="text-xs text-muted-foreground">{reason}</div>}
        </div>
        <button
          {...control}
          type="button"
          role="switch"
          aria-checked={value}
          aria-labelledby={`${id}-label`}
          aria-busy={busy || undefined}
          className="group flex h-control min-w-22 shrink-0 cursor-pointer items-center gap-2 rounded-md outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring disabled:cursor-default disabled:opacity-55"
          onClick={() => !busy && onChange(!value)}
        >
          <span aria-hidden className="relative h-5 w-8.5 shrink-0 rounded-full bg-input transition-colors group-aria-busy:opacity-60 group-aria-checked:bg-primary">
            <span className="absolute top-0.5 left-0.5 size-4 rounded-full bg-card transition-transform group-aria-checked:translate-x-3.5" />
          </span>
          <span aria-hidden>{word}</span>
        </button>
      </div>
      {message && <div id={`${id}-error`} role="alert" className="text-xs text-destructive">{message}</div>}
    </div>
  );
}

/** The mark that chooses one row of several, where the row itself says what it is. Its name is for screen readers. */
export function RowRadio({ name, label, checked, disabled, onChoose }: { /** The same for every row of the choice. */ name: string; /** "Keep “Store map”" */ label: string; checked: boolean; disabled?: boolean; onChoose: () => void }) {
  return (
    <label className="grid size-11 shrink-0 cursor-pointer place-items-center has-disabled:cursor-default md:size-8">
      <input type="radio" name={name} aria-label={label} className={cn(tick, "mt-0")} checked={checked} disabled={disabled} onChange={onChoose} />
    </label>
  );
}
