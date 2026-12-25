import * as React from "react";
import { Lock, TriangleAlert } from "lucide-react";

import { afterPress } from "@/lib/afterPress";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Field, boxClass, useField, type ControlProps, type FieldProps } from "./field";

function StoredRow({ id, stored, onReplace }: { id: string; stored: string; onReplace?: () => void }) {
  return (
    <div className="flex items-center gap-2.5 rounded-md border bg-card px-2.5 py-2">
      <span className="grid size-7.5 shrink-0 place-items-center rounded-lg bg-muted text-soft-foreground"><Lock className="size-4" aria-hidden /></span>
      <div className="min-w-0 flex-1">
        <div>Stored</div>
        <div className="text-xs break-words text-muted-foreground">{stored}</div>
      </div>
      {onReplace && <Button id={id} type="button" variant="outline" aria-describedby={`${id}-label`} onClick={onReplace}>Replace</Button>}
    </div>
  );
}

/** The box a new value is typed into: hidden while typed, with a way to look. */
function SecretBox({ control, label, lines, value, onChange, leave }: {
  control: ControlProps;
  label: string;
  lines?: boolean;
  value: string;
  onChange: (value: string) => void;
  leave: () => void;
}) {
  const [seen, setSeen] = React.useState(false);
  const shared = { ...control, value, spellCheck: false, onBlur: () => afterPress(leave) };
  if (lines) return <textarea {...shared} rows={4} className={cn(boxClass, "h-auto py-1.5 font-mono text-code")} onChange={(e) => onChange(e.target.value)} />;
  return (
    <div className="flex min-w-0 items-center gap-2">
      <input {...shared} type={seen ? "text" : "password"} autoComplete="new-password" className={cn(boxClass, "flex-1")} onChange={(e) => onChange(e.target.value)} />
      <Button type="button" variant="outline" aria-pressed={seen} aria-label={`${seen ? "Hide" : "Show"} what you typed in ${label}`} disabled={control.disabled} onClick={() => setSeen(!seen)}>
        {seen ? "Hide" : "Show"}
      </Button>
    </div>
  );
}

/**
 * A value the platform keeps and never shows again. `value` is null while the
 * stored one stays, and a string while a new one is being typed: only then is
 * anything sent.
 */
export function SecretField({ value, onChange, stored, min = 0, lines, missing, check, ...field }: FieldProps & {
  value: string | null;
  onChange: (value: string | null) => void;
  /** What is known of the stored value, such as who set it and when. False when
   * none is stored. */
  stored: string | false;
  min?: number;
  /** For a certificate or a key of several lines. */
  lines?: boolean;
  /** What to say when it is empty and needed. */
  missing?: string;
  /** What is wrong with what was typed, or "". It must not repeat it. */
  check?: (value: string) => string;
}) {
  const keeps = stored !== false && value === null;
  const typed = value ?? "";
  const { id, message, control, leave } = useField({
    ...field,
    blank: !keeps && typed === "",
    missing: missing ?? `Type the ${field.label.toLowerCase()}.`,
    check: () => {
      if (keeps) return "";
      return [...typed].length < min ? `${field.label} needs at least ${min} characters.` : (check?.(typed) ?? "");
    },
  });
  const replace = () => {
    onChange("");
    requestAnimationFrame(() => document.getElementById(id)?.focus());
  };
  if (keeps) {
    return (
      <Field {...field} id={id} message={message} group>
        <StoredRow id={id} stored={stored} onReplace={field.reason ? undefined : replace} />
      </Field>
    );
  }
  return (
    <Field {...field} id={id} message={message}>
      <SecretBox control={control} label={field.label} lines={lines} value={typed} onChange={onChange} leave={leave} />
      {stored !== false && (
        <div className="flex flex-wrap items-center gap-x-2">
          <Button type="button" variant="link" className="px-0" onClick={() => onChange(null)}>Keep the stored one</Button>
          <span className="text-xs text-muted-foreground">It stays in use until you save.</span>
        </div>
      )}
    </Field>
  );
}

/** A new secret, shown this one time. */
export function OnceValue({ label, value, help }: { label: string; value: string; help?: React.ReactNode }) {
  const [copied, setCopied] = React.useState(false);
  const copy = async () => {
    await navigator.clipboard.writeText(value);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };
  return (
    <div className="grid min-w-0 gap-1.5">
      <span className="font-semibold">{label}</span>
      <div className="flex gap-2 rounded-md bg-warn-surface p-2.5">
        <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warn" aria-hidden />
        Copy it now. The portal will not show it again.
      </div>
      <div className="flex items-center gap-2.5 rounded-md border bg-card px-2.5 py-2">
        <code className="min-w-0 flex-1 font-mono text-code break-all">{value}</code>
        <Button type="button" variant="outline" done={copied && "Copied"} onClick={() => void copy()}>Copy</Button>
      </div>
      {help && <div className="text-xs text-muted-foreground">{help}</div>}
    </div>
  );
}
