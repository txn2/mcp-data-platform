import { createContext, useContext, useId } from "react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { cn } from "@/lib/utils";

// Shared primitives for the kind-specific connection configuration forms.
// Extracted from ConnectionsPanel.tsx (#766) so each per-kind form stays a
// small, independently reviewable file that composes these controlled inputs.

export interface ConfigFormProps {
  config: Record<string, unknown>;
  onChange: (config: Record<string, unknown>) => void;
}

// MissingKeys is the config keys the last refused save named as required
// (#3248); a field whose configKey is one of them is marked Required until
// the next save.
export const MissingKeys = createContext<readonly string[]>([]);

// useRequiredMark is the error a field shows: its own, else "Required" when
// the last refused save named its key.
function useRequiredMark(
  error: string | null | undefined,
  configKey: string | undefined,
) {
  const missing = useContext(MissingKeys);
  if (error) return error;
  return configKey && missing.includes(configKey) ? "Required" : error;
}

// ConfigField is one labelled config value: an ui/input tied to its ui/label
// by a generated id, with the help text below. `sensitive` swaps the control
// to a password input and turns autofill off.
export function ConfigField({
  label,
  help,
  value,
  onChange,
  type = "text",
  placeholder,
  mono,
  sensitive,
  required,
  error,
  configKey,
  refused,
}: {
  label: string;
  help?: string;
  value: string;
  onChange: (v: string) => void;
  type?: "text" | "number";
  placeholder?: string;
  mono?: boolean;
  sensitive?: boolean;
  required?: boolean;
  // error is what is wrong with the value as typed, shown under the field.
  error?: string | null;
  // configKey is the config key the field edits, so a refusal naming it as
  // required marks the field.
  configKey?: string;
  // refused marks the value the last save was refused for, where an alert
  // already says why.
  refused?: boolean;
}) {
  error = useRequiredMark(error, configKey);
  const id = useId();
  const helpID = `${id}-help`;
  const errorID = `${id}-error`;
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id} className="gap-0.5 text-xs">
        {label}
        {required && <span className="text-destructive">*</span>}
      </Label>
      <Input
        id={id}
        type={sensitive ? "password" : type}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        autoComplete={sensitive ? "off" : undefined}
        aria-describedby={idsOf([
          [errorID, error],
          [helpID, help],
        ])}
        aria-invalid={error || refused ? true : undefined}
        className={cn(mono && "font-mono", error && "border-destructive")}
      />
      <FieldNote id={errorID} text={error} className="text-destructive" />
      <FieldNote id={helpID} text={help} className="text-muted-foreground" />
    </div>
  );
}

/** idsOf joins the ids of the notes a field shows, for aria-describedby. */
function idsOf(
  notes: [string, string | null | undefined][],
): string | undefined {
  const ids = notes.filter(([, text]) => Boolean(text)).map(([id]) => id);
  return ids.length > 0 ? ids.join(" ") : undefined;
}

/** FieldNote is a line under a field, such as its help or what is wrong with it. */
function FieldNote({
  id,
  text,
  className,
}: {
  id: string;
  text?: string | null;
  className: string;
}) {
  if (!text) return null;
  return (
    <p id={id} className={cn("text-xs", className)}>
      {text}
    </p>
  );
}

// ConfigGroup boxes the fields that only exist together — an auth mode's
// credentials, the TLS material, the static headers. It is a SectionCard on a
// muted surface so a group reads as a subsection of the Configuration card
// that contains it rather than a second card of equal weight.
export function ConfigGroup({
  title,
  action,
  children,
}: {
  title: React.ReactNode;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <SectionCard
      title={title}
      action={action}
      className="gap-2 rounded-md bg-muted/30 py-3 shadow-none"
    >
      <div className="space-y-3">{children}</div>
    </SectionCard>
  );
}

export interface ConfigOption {
  value: string;
  label: string;
}

// A Radix listbox item cannot carry an empty value, but several connection
// settings use "" for "unset" (no OIDC prompt parameter, no catalog). The
// empty choice travels under this sentinel and is translated back here, so no
// caller has to know about it.
const UNSET = "__unset__";

// ConfigSelect is one labelled choice among a fixed option set. `action` puts
// a control (a help link, typically) on the label's own row.
export function ConfigSelect({
  label,
  help,
  value,
  onChange,
  options,
  action,
  disabled,
}: {
  label: string;
  help?: React.ReactNode;
  value: string;
  onChange: (v: string) => void;
  options: ConfigOption[];
  action?: React.ReactNode;
  disabled?: boolean;
}) {
  const id = useId();
  const helpID = `${id}-help`;
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id} className="text-xs">
          {label}
        </Label>
        {action}
      </div>
      <Select
        value={value === "" ? UNSET : value}
        onValueChange={(v) => onChange(v === UNSET ? "" : v)}
        disabled={disabled}
      >
        <SelectTrigger
          id={id}
          className="w-full"
          aria-describedby={help ? helpID : undefined}
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o.value} value={o.value === "" ? UNSET : o.value}>
              {o.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {help && (
        <p id={helpID} className="text-xs text-muted-foreground">
          {help}
        </p>
      )}
    </div>
  );
}

// ConfigToggle is a boolean config value. It stays a hand-built switch rather
// than a vendored primitive: shadcn's Switch needs @radix-ui/react-switch,
// which this app does not depend on, and one accessible role="switch" button
// is cheaper than the dependency.
export function ConfigToggle({
  label,
  help,
  checked,
  onChange,
  disabled = false,
}: {
  label: string;
  help?: string;
  checked: boolean;
  onChange: (v: boolean) => void;
  // disabled renders the switch inert while keeping its stored value visible,
  // for states where the setting exists but cannot currently take effect.
  disabled?: boolean;
}) {
  const id = useId();
  return (
    <div className="flex items-start gap-3">
      <button
        id={id}
        type="button"
        role="switch"
        aria-checked={checked}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={cn(
          "relative mt-0.5 inline-flex h-5 w-9 shrink-0 rounded-full border-2 border-transparent transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50",
          disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer",
          checked ? "bg-primary" : "bg-muted",
        )}
      >
        <span
          className={cn(
            // The knob takes whichever surface is furthest from the off-state
            // `bg-muted` track in this mode — card in light, page in dark —
            // the same rule the image viewer's checkerboard follows.
            "pointer-events-none block h-4 w-4 rounded-full bg-card shadow-sm transition-transform dark:bg-background",
            checked ? "translate-x-4" : "translate-x-0",
          )}
        />
      </button>
      <div className="space-y-0.5">
        <Label htmlFor={id} className="text-xs">
          {label}
        </Label>
        {help && <p className="text-xs text-muted-foreground">{help}</p>}
      </div>
    </div>
  );
}

export function update(
  config: Record<string, unknown>,
  key: string,
  value: unknown,
): Record<string, unknown> {
  if (value === "" || value === undefined) {
    const next = { ...config };
    delete next[key];
    return next;
  }
  return { ...config, [key]: value };
}

// asStringMap normalizes a possibly-undefined/array/scalar value into
// Record<string, string>. The platform's redaction layer returns
// `static_headers` with values of "[REDACTED]" (a string), so the
// editor just sees strings here either way.
export function asStringMap(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
    return {};
  }
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof v === "string") {
      out[k] = v;
    }
  }
  return out;
}

// PEMTextarea is a multi-line variant of ConfigField for PEM-encoded
// material: the connection's TLS client key and CA bundle, and the
// signing key of an auth_mode=signed_jwt connection. Operators receive
// all of them as text from their PKI or vendor tooling, so the control
// is a paste target rather than a file picker.
export function PEMTextarea({
  label,
  help,
  value,
  onChange,
  placeholder,
  sensitive,
}: {
  label: string;
  help?: string;
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  sensitive?: boolean;
}) {
  const id = useId();
  const helpID = `${id}-help`;
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      <Textarea
        id={id}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        autoComplete={sensitive ? "off" : undefined}
        spellCheck={false}
        rows={5}
        aria-describedby={help ? helpID : undefined}
        // A PEM block needs its five rows before anything is pasted, so the
        // fixed sizing wins over ui/textarea's content sizing.
        className="field-sizing-fixed font-mono text-xs"
      />
      {help && (
        <p id={helpID} className="text-xs text-muted-foreground">
          {help}
        </p>
      )}
    </div>
  );
}
