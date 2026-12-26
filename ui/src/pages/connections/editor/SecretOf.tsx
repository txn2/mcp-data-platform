import * as React from "react";
import { KeyRound } from "lucide-react";

import { useSecrets } from "@/api/admin/hooks/secrets";
import type { Secret } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { NewSecret } from "@/pages/secrets/NewSecret";
import { storedSecret } from "../settingNames";
import { isKept, refTo, secretAt, withSecret } from "./config";
import { useEditor } from "./context";

const TYPED = "After saving, nobody can read it here.";

const forEverybody = "A connection serves everybody, so it cannot use a secret that is only for some personas.";

const itemOf = (s: Secret): PickItem => ({
  id: s.name,
  name: s.name,
  detail: s.waiting ? "No value yet" : `Allowed for ${s.allow_connections.length ? s.allow_connections.slice(0, 3).join(", ") : "no connection"}`,
  icon: KeyRound,
  reason: s.allow_personas.length ? forEverybody : undefined,
});

function useSecretSource(onNew: () => void): { source: PickSource; secrets?: Secret[] } {
  const { data, isPending, isError, refetch } = useSecrets();
  const secrets = data?.secrets;
  return {
    secrets,
    source: {
      word: ["stored secret", "stored secrets"], placeholder: "Search stored secrets", items: secrets?.map(itemOf), loading: isPending, failed: isError, onRetry: () => void refetch(),
      whenEmpty: "There is no stored secret yet.", add: { label: "Add a secret", onSelect: onNew },
    },
  };
}

// These read the secret when the connection is opened, the others at each call.
const HELD = ["trino", "s3", "appdb"];
const LATER: Record<string, string> = { true: "If its value is changed later, save this connection again to use the new one.", false: "It is read at each call, so a new value is used at once." };

/** What choosing a secret means for it: it has no value yet, or it is not allowed here so far. */
function AboutSecret({ secret, name }: { secret?: Secret; name: string }) {
  if (!secret) return null;
  return (
    <>
      {secret.waiting && <Note tone="warn" title="This secret has no value yet.">The connection can be saved. Calls are refused until someone enters a value. It then works without saving again.</Note>}
      {name && !secret.allow_connections.includes(name) && <p className="text-xs text-muted-foreground">Saving also allows this secret for the connection “{name}”.</p>}
    </>
  );
}

/** Chooses one of the stored secrets, or adds one. */
export function StoredSecretField({ label, value, onChange, required = true, help }: { label: string; value: string; onChange: (name: string) => void; required?: boolean; help?: React.ReactNode }) {
  const { kind, name } = useEditor();
  const [adding, setAdding] = React.useState(false);
  const { source, secrets } = useSecretSource(() => setAdding(true));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <PickOneField
        label={label} required={required} missing="Choose a stored secret." source={source} known={value ? [{ id: value, name: value, icon: KeyRound }] : []}
        value={value || null} onChange={(v) => onChange(v ?? "")} help={<>{help} {LATER[`${HELD.includes(kind)}`]}</>}
      />
      <AboutSecret secret={secrets?.find((s) => s.name === value)} name={name} />
      {adding && <NewSecret onClose={() => setAdding(false)} onSaved={(secret) => { onChange(secret); setAdding(false); }} />}
    </div>
  );
}

interface SecretProps {
  /** Its place in the settings: "password". */
  k: string;
  label: string;
  help?: React.ReactNode;
  required?: boolean;
  missing?: string;
  check?: (value: string) => string;
  /** For a key of several lines. */
  lines?: boolean;
  /** Why no stored secret can be used here. The value is only typed then. */
  typedOnly?: boolean;
  /** Takes an optional one out again: "Take the password out". */
  out?: string;
}

/** A secret: typed here, or one of the stored ones. One that is saved is never shown, and is asked for again when the address changed. */
export function SecretOf({ k, label, help, typedOnly, out, ...rest }: SecretProps) {
  const { config, start, replace, again } = useEditor();
  const value = secretAt(config, k);
  const chosen = storedSecret(value);
  const [picking, setPicking] = React.useState(chosen !== "");
  const [gone, setGone] = React.useState(false);
  const pick = !typedOnly && (picking || chosen !== "");
  const put = (next: string | undefined) => replace(withSecret(config, k, next));
  const takeOut = () => {
    setGone(true);
    setPicking(false);
    put(undefined);
    toast({ text: "It is taken out. It is gone after you save.", undo: () => { setGone(false); replace(withSecret(config, k, value)); } });
  };
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      {!typedOnly && (
        <SegmentField
          label={`${label} from`} value={pick ? "pick" : "type"} options={[{ value: "type", label: "Enter it here" }, { value: "pick", label: "A stored secret" }]}
          onChange={(how) => { setPicking(how === "pick"); setGone(false); put(how === "type" && isKept(start, k) ? secretAt(start, k) : undefined); }}
        />
      )}
      {pick ? (
        <StoredSecretField label={label} help={help} value={chosen} onChange={(name) => put(name ? refTo(name) : undefined)} />
      ) : (
        <TypedSecret {...rest} label={label} help={<>{help} {TYPED}</>} value={value} kept={isKept(start, k) && !gone} again={gone ? "" : again(k)} was={secretAt(start, k)} onChange={put} />
      )}
      {out && value !== "" && <Button type="button" variant="link" className="justify-self-start px-0" onClick={takeOut}>{out}</Button>}
    </div>
  );
}

interface TypedProps extends Omit<SecretProps, "k" | "typedOnly" | "out"> {
  value: string;
  /** One is saved, and it is still wanted. */
  kept: boolean;
  /** Why it has to be entered now, or "". */
  again: string;
  was: string;
  onChange: (value: string | undefined) => void;
}

function TypedSecret({ value, kept, again, was, onChange, required, missing, help, ...rest }: TypedProps) {
  const typed = value === was ? null : value;
  const change = (v: string | null) => onChange(v ?? was);
  if (!kept) {
    return (
      <>
        {again && <Note tone="warn">{again}</Note>}
        <SecretField {...rest} help={help} required={required || again !== ""} missing={missing} stored={false} value={value} onChange={change} />
      </>
    );
  }
  if (!again) return <SecretField {...rest} help={help} required missing="Enter the new one, or keep the stored one." stored="Saved with this connection" value={typed} onChange={change} />;
  return (
    <>
      <Note tone="warn">{again}</Note>
      <SecretField {...rest} help={help} required missing={missing} stored={false} value={typed ?? ""} onChange={change} />
    </>
  );
}
