import { type ReactNode, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { sayDoing } from "@/lib/question";

export interface PromptDialogField {
  name: string;
  label: string;
  help?: ReactNode;
  /** An example of the value. */
  placeholder?: string;
  defaultValue?: string;
  required?: boolean;
  monospace?: boolean;
  normalize?: (raw: string) => string;
  /** The most characters the thing accepts. Too many can be typed, and are explained. */
  max?: number;
  /** What is wrong with the value, such as a name already used, or "". */
  check?: (value: string) => string;
}

export interface PromptDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: ReactNode;
  fields: PromptDialogField[];
  confirmLabel?: string;
  cancelLabel?: string;
  loading?: boolean;
  error?: ReactNode;
  /** Anything else that is chosen with it, such as a folder. */
  children?: ReactNode;
  onConfirm: (values: Record<string, string>) => void | Promise<void>;
}

const LOSE = { title: "Discard your changes?", text: "Your changes have not been saved.", leave: "Discard", stay: "Keep editing" };

const start = (fields: PromptDialogField[]) => Object.fromEntries(fields.map((f) => [f.name, f.defaultValue ?? ""]));

const exampleHelp = (f: PromptDialogField) => (f.placeholder ? <>{f.help} For example: {f.placeholder}</> : f.help);

/** A name, or one or two short values, asked for without leaving the page. */
export function PromptDialog({ open, onOpenChange, title, description, fields, confirmLabel = "Save", cancelLabel = "Cancel", loading = false, error, children, onConfirm }: PromptDialogProps) {
  const [values, setValues] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [refused, setRefused] = useState("");
  const running = busy || loading;

  // Once per opening. Pages pass `fields` as a new array on every render, so
  // following it would put back the first value over what was typed.
  useEffect(() => {
    if (!open) return;
    setValues(start(fields));
    setRefused("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const typed = fields.some((f) => values[f.name] !== undefined && values[f.name]!.trim() !== (f.defaultValue ?? "") && values[f.name]!.trim() !== "");
  const send = async () => {
    if (running) return;
    setBusy(true);
    setRefused("");
    try {
      await onConfirm(values);
    } catch (err) {
      setRefused(err instanceof Error && err.message ? err.message : "Your changes could not be saved.");
    } finally {
      setBusy(false);
    }
  };
  const failure = running ? null : error || refused;

  return (
    <Sheet
      kind="small"
      open={open}
      onClose={() => onOpenChange(false)}
      title={title}
      dirty={typed}
      busy={running}
      question={LOSE}
      onSubmit={() => void send()}
      failure={failure}
      footer={
        <>
          <Button type="button" variant="outline" disabled={running} onClick={() => onOpenChange(false)}>{cancelLabel}</Button>
          <Button type="submit" busy={running && sayDoing(confirmLabel)}>{failure ? "Try again" : confirmLabel}</Button>
        </>
      }
    >
      {description && <div className="text-soft-foreground">{description}</div>}
      {fields.map((f) => (
        <TextField
          key={f.name}
          label={f.label}
          help={exampleHelp(f)}
          required={f.required}
          code={f.monospace}
          max={f.max}
          check={f.check}
          value={values[f.name] ?? ""}
          onChange={(raw) => { if (!running) setValues((was) => ({ ...was, [f.name]: f.normalize ? f.normalize(raw) : raw })); }}
        />
      ))}
      {children}
    </Sheet>
  );
}
