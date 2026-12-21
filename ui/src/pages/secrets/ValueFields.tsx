import { useId } from "react";
import type { SecretKind } from "@/api/admin/types";
import { ConfigField, ConfigSelect } from "@/pages/settings/connections/fields";
import { SEED_EXAMPLE, type SecretForm } from "./secretForm";

const KINDS = [
  { value: "value", label: "Value" },
  { value: "totp", label: "Authenticator seed" },
];

/** ValueFields are the kind and the value or seed typed for it. A new secret
 * can leave the value for later, and one waiting for it is given it above. */
export function ValueFields({
  form,
  creating,
  waiting,
  set,
}: {
  form: SecretForm;
  creating: boolean;
  waiting: boolean;
  set: <K extends keyof SecretForm>(key: K) => (value: SecretForm[K]) => void;
}) {
  const seed = form.kind === "totp";
  return (
    <>
      <ConfigSelect
        label="Kind"
        value={form.kind}
        onChange={(v) => set("kind")(v as SecretKind)}
        options={KINDS}
        help={
          seed
            ? "The seed is never sent. A request writes {{totp:<name>}} and is sent the code for that moment, one request per period."
            : "Sent where a request writes {{secret:<name>}}, and redacted from what comes back."
        }
      />
      {creating && <LaterChoice seed={seed} later={form.later} onChange={set("later")} />}
      {!form.later && !waiting && (
        <ConfigField
          label={valueLabel(seed, creating)}
          required={creating}
          sensitive
          mono={seed}
          value={form.value}
          onChange={set("value")}
          placeholder={seed ? SEED_EXAMPLE : undefined}
          help={valueHelp(seed, creating)}
        />
      )}
    </>
  );
}

/** LaterChoice creates the secret before its value or seed is known (#3199). */
function LaterChoice({ seed, later, onChange }: { seed: boolean; later: boolean; onChange: (later: boolean) => void }) {
  const id = useId();
  const what = seed ? "seed" : "value";
  return (
    <div className="flex items-start gap-2">
      <input
        id={id}
        type="checkbox"
        className="mt-0.5 size-4 accent-primary"
        checked={later}
        onChange={(e) => onChange(e.target.checked)}
        aria-describedby={`${id}-help`}
      />
      <div>
        <label htmlFor={id} className="text-sm">
          Enter the {what} later
        </label>
        <p id={`${id}-help`} className="text-xs text-muted-foreground">
          Connections can name this secret now. Calls that need it are refused until it has a {what}.
        </p>
      </div>
    </div>
  );
}

/** valueLabel names the field the value or seed is typed into. */
function valueLabel(seed: boolean, creating: boolean): string {
  if (seed) return creating ? "Seed" : "New seed";
  return creating ? "Value" : "New value";
}

/** valueHelp says what the field takes and what saving it does. */
function valueHelp(seed: boolean, creating: boolean): string {
  const kept = creating ? "Never shown again after it is saved." : "Leave empty to keep the stored one.";
  if (!seed) return creating ? kept : "Leave empty to keep the stored value.";
  return `The otpauth://totp/... URI the provider's QR code holds, or the bare base32 seed. ${kept}`;
}
