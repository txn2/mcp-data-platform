import { useRef, useState, type RefObject } from "react";
import { Eye, EyeOff } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Field, useField } from "@/components/ui/field";
import { Form } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Buttons } from "./Frame";

const LABEL = "Access key";
const HELP = "A long line of letters and numbers. You made it in Settings, or an administrator gave it to you.";

/**
 * The box the key is typed or pasted into. Not SecretField: this key belongs to
 * somebody else's list of keys, so the browser must neither offer to keep it,
 * as it does for a password box, nor send it to its spelling service. The box
 * has no name, so a form sent without the script carries nothing in its address.
 */
function KeyField({ box, value, onChange, error, busy, start }: {
  box: RefObject<HTMLInputElement | null>;
  value: string;
  onChange: (value: string) => void;
  error: string;
  busy: boolean;
  start: boolean;
}) {
  const [seen, setSeen] = useState(false);
  const { id, message, control, leave } = useField({ label: LABEL, help: HELP, required: true, error, blank: value.trim() === "", missing: "Type or paste the key first.", check: () => "" });
  return (
    <Field id={id} label={LABEL} help={HELP} required message={message}>
      <div className="flex min-w-0 items-center gap-2">
        <Input
          {...control}
          ref={box}
          type="text"
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          data-1p-ignore
          data-lpignore="true"
          autoFocus={start}
          readOnly={busy}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          onBlur={leave}
          style={{ WebkitTextSecurity: seen ? "none" : "disc" } as React.CSSProperties}
          className="flex-1 font-mono"
        />
        <Button type="button" variant="outline" size="lg" aria-label={`${seen ? "Hide" : "Show"} the key`} onClick={() => setSeen(!seen)}>
          {seen ? <EyeOff /> : <Eye />}{seen ? "Hide" : "Show"}
        </Button>
      </div>
    </Field>
  );
}

/** Signing in with a key. A refused key stays, so that it can be looked at and put right. */
export function KeyForm({ onUse, main, start = false }: {
  /** Signs in, or throws an error whose message says why not. */
  onUse: (key: string) => Promise<void>;
  /** It is the only way in here. */
  main: boolean;
  /** The cursor starts in the field. */
  start?: boolean;
}) {
  const box = useRef<HTMLInputElement>(null);
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const change = (value: string) => {
    setKey(value);
    setError("");
  };
  const send = async () => {
    if (busy) return;
    setError("");
    setBusy(true);
    try {
      await onUse(key.trim());
    } catch (e) {
      setError(e instanceof Error ? e.message : "The key was not checked. Try again.");
      box.current?.focus();
    }
    setBusy(false);
  };
  return (
    <Form className="gap-3" onSubmit={() => void send()}>
      <KeyField box={box} value={key} onChange={change} error={error} busy={busy} start={start} />
      <Buttons>
        <Button type="submit" size="lg" variant={main ? "default" : "outline"} busy={busy && "Checking the key…"}>Sign in with the key</Button>
      </Buttons>
    </Form>
  );
}
