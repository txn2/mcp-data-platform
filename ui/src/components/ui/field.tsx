import * as React from "react";

import { cn } from "@/lib/utils";
import { FormContext } from "./form";

/** What every shared field takes. */
export interface FieldProps {
  label: string;
  /** What to enter and what will happen. Always in view, never in a hint. */
  help?: React.ReactNode;
  required?: boolean;
  /** A refusal from the server, shown until the value changes. */
  error?: string;
  /** Why the field cannot be changed now. Turns it off. */
  reason?: React.ReactNode;
  className?: string;
}

/** What the control itself needs, to be spread on it. */
export interface ControlProps {
  id: string;
  "aria-describedby"?: string;
  "aria-invalid"?: true;
  "aria-required"?: true;
  disabled?: boolean;
}

const article = (word: string) => (/^[aeio]/i.test(word) ? "an" : "a");

/** "Type a name, such as Weekly sales." */
export const typeOne = (label: string, example?: string) =>
  `Enter ${article(label)} ${label.charAt(0).toLowerCase()}${label.slice(1)}${example ? `, such as ${example}` : ""}.`;

interface Checked extends FieldProps {
  blank: boolean;
  /** What to say when a needed value is missing. */
  missing: string;
  /** What is wrong with a value that is there, or "". */
  check: () => string;
}

/** The parts around a control that are there, by their ids. */
const describedBy = (id: string, parts: Record<string, unknown>) => Object.keys(parts).filter((part) => parts[part]).map((part) => `${id}-${part}`).join(" ");

/**
 * When a field says what is wrong: on leaving it, or when the form is sent, and
 * never while a person is still typing it for the first time. Once it has said
 * so, it follows every change until the value is right.
 */
export function useField({ label, help, required, error, reason, blank, missing, check }: Checked) {
  const id = React.useId();
  const form = React.useContext(FormContext);
  const [shown, setShown] = React.useState(false);
  const wrong = () => {
    if (reason) return "";
    if (blank) return required ? missing : "";
    return check();
  };
  const problem = wrong();
  const now = { wrong, needed: Boolean(required && blank && !reason) };
  const latest = React.useRef(now);
  React.useEffect(() => {
    latest.current = now;
  });
  React.useEffect(
    () => form?.register(id, { label, problem: () => latest.current.wrong(), needed: () => latest.current.needed, reveal: () => setShown(true) }),
    [form, id, label],
  );
  React.useEffect(() => {
    if (problem === "") setShown(false);
  }, [problem]);

  const message = (shown && problem) || error || "";
  const control: ControlProps = {
    id,
    "aria-describedby": describedBy(id, { error: message, help, reason, note: true }),
    "aria-invalid": message ? true : undefined,
    "aria-required": required ? true : undefined,
    disabled: reason ? true : undefined,
  };
  return { id, message, control, leave: () => !blank && problem !== "" && setShown(true) };
}

/** The frame around a control: label, help, error, and what the value means. */
export function Field({
  id,
  label,
  help,
  required,
  message,
  reason,
  note,
  group = false,
  className,
  children,
}: Omit<FieldProps, "error"> & {
  id: string;
  message: string;
  /** What the value comes to, such as "That is 3 days." */
  note?: React.ReactNode;
  /** The control is several, named together by this label. */
  group?: boolean;
  children: React.ReactNode;
}) {
  const Label = group ? "span" : "label";
  return (
    <div data-slot="field" className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1", className)}>
      <div className="flex flex-wrap items-baseline gap-1.5">
        <Label id={`${id}-label`} className="font-semibold" {...(group ? {} : { htmlFor: id })}>
          {label}
        </Label>
        {!required && !group && <span className="text-xs text-muted-foreground">Optional</span>}
      </div>
      {help && <div id={`${id}-help`} className="text-xs text-muted-foreground">{help}</div>}
      {children}
      {message && <div id={`${id}-error`} role="alert" className="text-xs break-words text-destructive">{message}</div>}
      <div id={`${id}-note`} className="text-xs text-muted-foreground empty:hidden">{note}</div>
      {reason && <div id={`${id}-reason`} className="text-xs text-muted-foreground">{reason}</div>}
    </div>
  );
}

/** The look of a box a person types in. */
export const boxClass =
  "h-field w-full min-w-0 rounded-md border border-input bg-card px-2.5 text-field text-foreground outline-none placeholder:text-muted-foreground focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring disabled:cursor-default disabled:border-dashed disabled:bg-background disabled:text-muted-foreground aria-invalid:border-destructive";
