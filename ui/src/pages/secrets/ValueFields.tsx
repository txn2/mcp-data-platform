import * as React from "react";

import type { SecretValueInput } from "@/api/admin/hooks/secrets";
import { RadioField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { SecretField } from "@/components/ui/secret-field";
import { readSetupKey, sayCodes, wrongSetupKey } from "@/lib/setupKey";

/** How a value is typed: a key of several lines is stored like any other value. */
export type Shape = "value" | "lines" | "totp";

export interface ValueDraft {
  shape: Shape;
  value: string;
  ends: string;
}

export const noValue = (shape: Shape = "value"): ValueDraft => ({ shape, value: "", ends: "" });
export const kindOf = (d: ValueDraft) => (d.shape === "totp" ? "totp" : "value");
export const valueInput = (d: ValueDraft): SecretValueInput => ({ kind: kindOf(d), value: d.value, ...(d.ends && d.shape !== "totp" ? { value_ends_on: d.ends } : {}) });

const MOST = 65_536;
const tooLarge = (v: string) => (new Blob([v]).size > MOST ? "It is larger than 64 KB." : "");
const isLater = (day: string) => new Date(`${day}T00:00`).getTime() > Date.now();

const SHAPES: { value: Shape; label: string; help: string }[] = [
  { value: "value", label: "A password, key or token", help: "On one line." },
  { value: "lines", label: "A key with several lines", help: "Such as a private key or a key file." },
  { value: "totp", label: "Codes for a sign-in in two steps", help: "The portal makes the code of the moment, as an authenticator app does." },
];

interface FieldsProps {
  d: ValueDraft;
  onChange: (d: ValueDraft) => void;
}

/** What kind of value it is. What was typed goes along where it can. */
export function ShapeField({ d, onChange, children }: FieldsProps & { children?: React.ReactNode }) {
  const keeps = (shape: Shape) => shape !== "totp" && d.shape !== "totp" && (shape === "lines" || !d.value.includes("\n"));
  return (
    <>
      <RadioField label="Kind" value={d.shape} options={SHAPES} onChange={(shape) => onChange({ ...d, shape, value: keeps(shape) ? d.value : "" })} />
      {children}
    </>
  );
}

/** The value itself, and the day it runs out. */
export function ValueFields({ d, onChange, isNew }: FieldsProps & { isNew: boolean }) {
  const label = isNew ? "Value" : "New value";
  const set = (value: string | null) => onChange({ ...d, value: value ?? "" });
  // A box of its own for each kind, so that no message of one stays with another.
  if (d.shape === "totp") return <SetupKey key="totp" value={d.value} onChange={set} />;
  return (
    <React.Fragment key={d.shape}>
      <SecretField
        label={label}
        required
        stored={false}
        value={d.value}
        onChange={set}
        lines={d.shape === "lines"}
        min={6}
        missing="Enter the value."
        check={tooLarge}
        help={d.shape === "lines" ? "Paste all lines, also the first and the last one. After saving, nobody can read it here." : "At least 6 characters. After saving, nobody can read it here."}
      />
      <DateField label="It runs out on" value={d.ends} onChange={(ends) => onChange({ ...d, ends })} help="If the service gave you a day. The list of secrets then shows when a new one is needed." check={(v) => (!v || isLater(v) ? "" : "Choose a day after today.")} />
    </React.Fragment>
  );
}

function SetupKey({ value, onChange }: { value: string; onChange: (value: string | null) => void }) {
  return (
    <div>
      <SecretField
        label="Setup key"
        required
        stored={false}
        value={value}
        onChange={onChange}
        missing="Enter the setup key."
        check={wrongSetupKey}
        help="The service shows it when you set up an authenticator app, often behind “Can’t scan the code?”. The address from the QR code, which begins with otpauth://, can be used too."
      />
      {value && !wrongSetupKey(value) && <p role="status" className="mt-1.5 text-muted-foreground">{sayCodes(readSetupKey(value))}.</p>}
    </div>
  );
}
