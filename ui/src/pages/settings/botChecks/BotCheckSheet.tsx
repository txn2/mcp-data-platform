import { useState } from "react";

import { usePutBotCheck, useSecrets } from "@/api/admin/hooks";
import { useNewSecret } from "@/api/admin/hooks/secrets";
import type { BotCheck, BotCheckProvider } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { DurationField, NumberField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { sameValue } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { useEntrySave } from "../section/useEntrySave";
import { formOf, inputOf, KINDS, LEAST, levelOf, LEVELS, MOST, nameProblem, newCheck, sayForms, sayLevel, secretProblem, siteKeyProblem, tidyName, waitSentence, type CheckForm, type LevelChoice } from "./rules";
import { secretInput, secretsSource } from "./secret";

interface Props {
  /** The one that is edited. Left out for a new one. */
  check?: BotCheck;
  version?: string;
  /** Names that are in use. */
  taken: string[];
  /** The platform cannot make puzzles: its signing key is missing. */
  noKey: boolean;
  onClose: () => void;
  onSaved: (name: string) => void;
}

interface FieldsProps {
  f: CheckForm;
  set: (part: Partial<CheckForm>) => void;
}

/** Stores the typed secret key first, where there is one, and then the check that names it. */
function useSaveCheck({ check, version }: Props, f: CheckForm, set: FieldsProps["set"]) {
  const put = usePutBotCheck();
  const store = useNewSecret();
  const { save, busy, failure } = useEntrySave();
  const name = check?.name ?? tidyName(f.name);
  const secretFor = async () => {
    if (f.kind === "pow") return "";
    if (f.keyFrom === "stored") return f.stored!;
    const { name: stored } = await store.mutateAsync({ name: tidyName(f.secretName), ...secretInput(name, f.typed.trim()) });
    // It is stored now, whatever becomes of the check: the next press must not store it again.
    set({ keyFrom: "stored", stored, typed: "", secretName: "" });
    return stored;
  };
  const send = () => save({ section: "bot-checks", entry: name, version: check && (version ?? "0"), taken: `This name is already used by a bot check or a secret. Choose another name.` }, async (v) => put.mutateAsync({ name, input: inputOf(f, await secretFor()), version: v }));
  return { send, busy, failure, name };
}

const kindsOf = (noKey: boolean) => (Object.keys(KINDS) as BotCheckProvider[]).map((k) => ({ value: k, label: KINDS[k].name, help: KINDS[k].help, reason: k === "pow" && noKey ? "Not available, because the platform has no signing key." : undefined }));

/** A new bot check, or one that is edited beside the list. */
export function BotCheckSheet(props: Props) {
  const { check, taken, noKey, onClose, onSaved } = props;
  const [start] = useState(() => (check ? formOf(check) : newCheck(noKey ? "turnstile" : "pow")));
  const [f, setForm] = useState(start);
  const [asking, setAsking] = useState(false);
  const set = (part: Partial<CheckForm>) => setForm((now) => ({ ...now, ...part }));
  const { send, busy, failure, name } = useSaveCheck(props, f, set);
  const uses = check?.used_by.length ?? 0;
  const save = async () => {
    const saved = await send();
    setAsking(false);
    if (!saved) return;
    toast({ text: check ? `${name} was saved` : `${name} was added. You can now choose it in a form or endpoint.` });
    onSaved(name);
  };
  const submit = () => (uses > 0 && check!.provider !== f.kind ? setAsking(true) : void save());
  const [title, act, doing] = check ? ["Edit bot check", "Save", "Saving…"] : ["Add bot check", "Add", "Adding…"];
  return (
    <>
      <Sheet
        open
        kind="side"
        onClose={onClose}
        title={title}
        about={check?.name}
        dirty={!sameValue(f, start)}
        busy={busy}
        failure={failure}
        onSubmit={submit}
        footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && doing}>{act}</Button></>}
      >
        <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
          {uses > 0 && <Note><b>{sayForms(uses)} {uses === 1 ? "uses" : "use"} this.</b> Changes apply to the next submission.</Note>}
          <RadioField label="Type" required value={f.kind} onChange={(kind) => set({ kind })} options={kindsOf(noKey)} />
          <Name check={check} taken={taken} f={f} set={set} />
          {f.kind === "pow" ? <Puzzle f={f} set={set} /> : <Account f={f} set={set} />}
        </div>
      </Sheet>
      {asking && <Changing kind={f.kind} uses={uses} busy={busy} onSave={() => void save()} onBack={() => setAsking(false)} />}
    </>
  );
}

function Name({ check, taken, f, set }: FieldsProps & Pick<Props, "check" | "taken">) {
  if (check) return <div className="grid gap-0.5"><span className="font-semibold">Name</span><span className="wrap-anywhere">{check.name}</span><span className="text-xs text-muted-foreground">The name cannot be changed, because forms and endpoints refer to it.</span></div>;
  return <div onBlur={() => set({ name: tidyName(f.name) })}><TextField label="Name" required missing="Enter a name." max={63} example="contact-forms" check={(v) => nameProblem(v, taken)} help="Shown when someone chooses a check. Use lowercase letters, numbers, - and _. The name cannot be changed later." value={f.name} onChange={(v) => set({ name: v })} /></div>;
}

const HOW: { value: LevelChoice; label: string; help?: string }[] = [
  ...(Object.keys(LEVELS) as (keyof typeof LEVELS)[]).map((k) => ({ value: k, label: sayLevel(LEVELS[k]), help: waitSentence(LEVELS[k]) })),
  { value: "own", label: "Custom level" },
];
const TIMES = ["s", "m", "h"] as ("s" | "m" | "h")[];
const LIMITS = { required: true, plain: true, min: LEAST, max: MOST };

/** How hard the calculation is, and what happens when many answers arrive. */
function Puzzle({ f, set }: FieldsProps) {
  const usual = levelOf(f);
  const [more, setMore] = useState(false);
  const own = (
    <>
      <NumberField {...LIMITS} label="Level" example="16" help="From 8 to 28. Each step doubles the time. Easy is 14, normal is 16, hard is 19." value={f.level} onChange={(level) => set({ level })} />
      <p className="text-xs text-muted-foreground">{waitSentence(f.level)}</p>
    </>
  );
  const hardestProblem = (n: number) => (usual !== null && n < usual ? `The highest level cannot be lower than the normal level, ${usual}.` : "");
  // A mistake that is folded away could not be found.
  const open = more || (f.hardest !== null && hardestProblem(f.hardest) !== "");
  return (
    <>
      <RadioField label="Difficulty" value={f.how} onChange={(how) => set({ how })} options={HOW} under={{ own }} />
      <p className="text-xs text-muted-foreground">Times are for a typical computer. An old phone takes about four times as long.</p>
      <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={open} onClick={() => setMore(!open)}>{open ? "Hide" : "Show"} settings for heavy traffic</Button></div>
      {open && (
        <>
          <NumberField label="Increase the difficulty after" required plain min={1} max={100_000} example="30" unit="submissions per minute" help="Counted for each form or endpoint. At twice this number the level rises by one, at four times by two." value={f.rate} onChange={(rate) => set({ rate })} />
          <div className="grid gap-1">
            <NumberField {...LIMITS} label="Highest level" example="22" help="The difficulty never goes above this level." also={hardestProblem} value={f.hardest} onChange={(hardest) => set({ hardest })} />
            <p className="text-xs text-muted-foreground">{waitSentence(f.hardest, "then ")}</p>
          </div>
          <DurationField label="Challenge expires after" required units={TIMES} min={5} max={3600} example="5 minutes" help="After this time, the browser has to solve a new challenge." value={f.ttl} onChange={(ttl) => set({ ttl })} />
        </>
      )}
    </>
  );
}

const WHERE: Record<Exclude<BotCheckProvider, "pow">, string> = { turnstile: "Find it in your Cloudflare account under Turnstile", hcaptcha: "Find it in your hCaptcha account under Sites" };

/** The two keys of an account at the service. */
function Account({ f, set }: FieldsProps) {
  const secrets = useSecrets();
  const names = secrets.data?.secrets.map((s) => s.name) ?? [];
  const stored = <PickOneField label="Stored secret" required missing="Choose a secret." source={secretsSource(secrets)} value={f.stored} onChange={(next) => set({ stored: next })} />;
  return (
    <>
      <TextField label="Site key" required missing="Enter the site key." max={200} code check={siteKeyProblem} help={`${WHERE[f.kind as keyof typeof WHERE]}. The site key is public.`} value={f.siteKey} onChange={(siteKey) => set({ siteKey })} />
      <RadioField
        label="Secret key"
        value={f.keyFrom}
        onChange={(keyFrom) => set({ keyFrom })}
        options={[{ value: "new", label: "Enter a new key", help: "It is stored under Secrets, for bot checks only." }, { value: "stored", label: "Use a stored secret" }]}
        under={{ stored }}
      />
      {f.keyFrom === "new" && (
        <>
          <SecretField label="Secret key" required missing="Enter the secret key." stored={false} check={(v) => secretProblem(v, f.siteKey)} help="The key is not shown again after you save it." value={f.typed} onChange={(typed) => set({ typed: typed ?? "" })} />
          <div onBlur={() => set({ secretName: tidyName(f.secretName) })}>
            <TextField label="Secret name" required missing="Enter a name." max={63} example="contact-forms-key" check={(v) => (names.includes(tidyName(v)) ? "A secret with this name already exists. Select “Use a stored secret”, or enter another name." : "")} value={f.secretName} onChange={(secretName) => set({ secretName })} />
          </div>
        </>
      )}
    </>
  );
}

function Changing({ kind, uses, busy, onSave, onBack }: { kind: BotCheckProvider; uses: number; busy: boolean; onSave: () => void; onBack: () => void }) {
  return (
    <Sheet
      open
      kind="question"
      onClose={onBack}
      busy={busy}
      title={`Change to ${KINDS[kind].name}?`}
      footer={<><Button type="button" variant="outline" onClick={onBack}>Keep editing</Button><Button type="button" busy={busy && "Saving…"} onClick={onSave}>Change</Button></>}
    >
      <p>{sayForms(uses)} {uses === 1 ? "uses" : "use"} this check. Forms in this portal use the new check from the next submission.{kind !== "pow" && " A page with its own code must include the widget, or its form cannot be submitted."}</p>
    </Sheet>
  );
}
