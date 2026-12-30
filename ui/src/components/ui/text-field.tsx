import { Search } from "lucide-react";

import { afterPress } from "@/lib/afterPress";
import { showNumber } from "@/lib/quantity";
import { cn } from "@/lib/utils";
import { Field, boxClass, typeOne, useField, type FieldProps } from "./field";

const length = (s: string) => [...s].length;
const MAIL = /^[^\s@<>,;]+@[^\s@<>,;]+\.[^\s@<>,;]{2,}$/;

/** A pasted "Name <address>" or mailto: link becomes the address. */
export const cleanAddress = (text: string) =>
  (/<([^<>]+)>/.exec(text)?.[1] ?? text).replace(/^mailto:/i, "").replace(/\?.*$/, "").trim();

interface TextProps extends FieldProps {
  value: string;
  onChange: (value: string) => void;
  /** The most characters the product accepts. Said up front, counted near the end. */
  max?: number;
  example?: string;
  /** What to say when a needed text is missing, where why it is needed helps. */
  missing?: string;
  /** What is wrong with the value, or "". */
  check?: (value: string) => string;
}

function useText({ value, max, example, missing, check, ...field }: TextProps, kind?: "email") {
  const over = max === undefined ? 0 : length(value) - max;
  const problem = () => {
    if (over > 0) return `${field.label} can have up to ${showNumber(max!)} characters. Remove ${showNumber(over)}.`;
    if (kind === "email" && !MAIL.test(value.trim())) {
      return `“${value.slice(0, 60)}” is not a complete address. Use the format ${example ?? "name@example.com"}.`;
    }
    return check?.(value) ?? "";
  };
  const state = useField({ ...field, blank: value.trim() === "", missing: missing ?? typeOne(field.label, example), check: problem });
  const near = max !== undefined && length(value) > max * 0.8;
  const help = max === undefined ? field.help : <>{field.help} Up to {showNumber(max)} characters.</>;
  const note = near ? `${showNumber(length(value))} of ${showNumber(max!)}` : undefined;
  return { ...state, frame: { ...field, help, note, id: state.id, message: state.message } };
}

/** One line of text. */
export function TextField({
  kind,
  prefix,
  code,
  autoComplete = "off",
  ...props
}: TextProps & {
  kind?: "email";
  /** What always stands before the value, such as the start of an address. */
  prefix?: string;
  /** A value a person copies letter by letter. */
  code?: boolean;
  autoComplete?: string;
}) {
  const { value, onChange } = props;
  const { control, leave, frame } = useText(props, kind);
  const tidy = () => {
    const clean = kind === "email" ? cleanAddress(value) : value.trim();
    if (clean !== value) onChange(clean);
    leave();
  };
  const input = (className: string) => (
    <input
      {...control}
      className={cn(className, code && "font-mono")}
      value={value}
      inputMode={kind === "email" ? "email" : undefined}
      spellCheck={kind || code || prefix ? false : undefined}
      autoComplete={autoComplete}
      onChange={(e) => onChange(e.target.value)}
      onBlur={() => afterPress(tidy)}
    />
  );
  return (
    <Field {...frame}>
      {prefix === undefined ? (
        input(boxClass)
      ) : (
        <div className="flex min-w-0 rounded-md border border-input bg-card focus-within:outline-2 focus-within:outline-solid focus-within:outline-offset-1 focus-within:outline-ring has-aria-invalid:border-destructive has-disabled:border-dashed has-disabled:bg-background">
          <span className="flex max-w-3/5 items-center truncate pl-2.5 text-muted-foreground">{prefix}</span>
          {input("h-field min-w-15 flex-1 bg-transparent pr-2.5 pl-px text-field outline-none disabled:text-muted-foreground")}
        </div>
      )}
    </Field>
  );
}

/** Several lines of text. */
export function TextAreaField({ rows = 3, code, ...props }: TextProps & { rows?: number; /** Text for a program, such as JSON. */ code?: boolean }) {
  const { control, leave, frame } = useText(props);
  return (
    <Field {...frame}>
      <textarea
        {...control}
        rows={rows}
        className={cn(boxClass, "block h-auto min-h-17 resize-y py-1.5 leading-normal", code && "font-mono text-code")}
        spellCheck={code ? false : undefined}
        value={props.value}
        onChange={(e) => props.onChange(e.target.value)}
        onBlur={() => afterPress(leave)}
      />
    </Field>
  );
}

/** Looks for something in what is on the page. */
export function SearchBox({ label, value, className, onChange }: { label: string; value: string; className?: string; onChange: (typed: string) => void }) {
  return (
    <div className={cn("relative min-w-0", className)}>
      <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <input type="search" aria-label={label} placeholder={label} className={cn(boxClass, "pl-8")} value={value} onChange={(e) => onChange(e.target.value)} />
    </div>
  );
}
