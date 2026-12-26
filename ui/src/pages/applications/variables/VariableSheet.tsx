import { useMemo, useState } from "react";
import { KeyRound } from "lucide-react";

import { findUsableSecrets, type UsableSecret } from "@/api/applications/secrets";
import { readVariables, useVariableWrites, type Variable } from "@/api/applications/variables";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { ListField, RadioField, type Option } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";
import { ALL, checkName, cleanName, draftsOf, NAME_MOST, readValue, VALUE_MOST, valuesFrom, type Draft, type Drafts } from "./valueParts";

/** The secrets this person may write in a value, found by the server while somebody types. */
const secretsFor = (app: string): PickSource => ({
  word: ["secret", "secrets"],
  placeholder: "Search secrets",
  whenEmpty: "There is no secret you can use. An administrator can add one or give you access to one.",
  search: async (text, signal) => {
    const { items, total } = await findUsableSecrets(app, text, signal);
    return { total, items: items.map((s) => ({ id: s.placeholder, name: s.name, icon: KeyRound, detail: saySecret(s) })) };
  },
});

const saySecret = ({ connections, waiting }: UsableSecret) =>
  [waiting ? "It has no value yet" : "", connections?.length ? `For ${connections.join(", ")}` : "Cannot be used with a connection yet"].filter(Boolean).join(". ");

const knownSecret = (placeholder: string | null): PickItem[] => (placeholder ? [{ id: placeholder, name: readValue(placeholder).secret ?? placeholder, icon: KeyRound }] : []);

interface ValueProps {
  draft: Draft;
  onChange: (next: Draft) => void;
  secrets: PickSource;
}

/** The text or the secret, once it is said which of them it is. */
function ValueBody({ draft, onChange, secrets }: ValueProps) {
  if (draft.kind === "text") return <TextAreaField label="Text" required missing="Enter the text." rows={2} max={VALUE_MOST} value={draft.text} onChange={(text) => onChange({ ...draft, text })} />;
  if (draft.kind === "secret") return <PickOneField label="Secret" required missing="Select a secret." source={secrets} known={knownSecret(draft.secret)} value={draft.secret} onChange={(secret) => onChange({ ...draft, secret })} />;
  return null;
}

const COMMON: Option<Draft["kind"]>[] = [
  { value: "text", label: "A text", help: "The owner and administrators can read it. Do not type a password or key here." },
  { value: "secret", label: "A secret", help: "The value stays hidden. It is filled in when a request is sent." },
];
const NO_COMMON: Option<Draft["kind"]> = { value: "none", label: "No common value", help: "Each environment has its own value." };
/** Where there is no value for all of them. */
const ONLY: Option<Draft["kind"]>[] = [{ value: "none", label: "No value" }, { value: "text", label: "A text" }, { value: "secret", label: "A secret" }];
const OWN: Option<Draft["kind"]>[] = [{ value: "none", label: "The value for all environments" }, { value: "text", label: "Another text" }, { value: "secret", label: "Another secret" }];

type Versioned = Variable & { updated_by?: string; updated_at?: string };
const sayValue = (v: Variable, environment: string) => {
  const value = v.values?.find((x) => x.environment === environment)?.value;
  if (value === undefined) return "No value of its own";
  const { secret, text } = readValue(value);
  return secret ? `Secret ${secret}` : text || "Empty text";
};

const NEW: Versioned = { name: "", version: "", values: null, read_by: null };

/** What is typed, and what became of saving it. */
function useDrafted(app: string, environments: string[], variable: Variable | undefined, onClose: () => void) {
  const start: Versioned = variable ?? NEW;
  const [name, setName] = useState(start.name);
  const [drafts, setDrafts] = useState<Drafts>(() => draftsOf(variable, environments));
  const { save } = useVariableWrites(app);
  const first = useSavedFirst<Versioned>({
    start,
    read: async () => (await readVariables(app)).find((v) => v.name === start.name) ?? start,
    differ: (was, theirs) => [ALL, ...environments].filter((p) => sayValue(was, p) !== sayValue(theirs, p)).map((p) => ({ label: p === ALL ? "Value for all environments" : `Value in ${p}`, theirs: sayValue(theirs, p) })),
    onTheirs: (theirs) => setDrafts(draftsOf(theirs, environments)),
  });
  const values = valuesFrom(drafts);
  const dirty = name !== start.name || JSON.stringify(values) !== JSON.stringify(valuesFrom(draftsOf(variable, environments)));
  const caught = (e: unknown) => variable && void first.caught(e).then((clash) => clash && save.reset());
  return {
    name, setName, drafts, save, dirty, note: first.note,
    put: (environment: string) => (next: Draft) => setDrafts({ ...drafts, [environment]: next }),
    reason: first.note ? "Select which values to keep first." : Object.keys(values).length === 0 ? "Give it a value in at least one environment." : undefined,
    send: () => (variable && !dirty ? onClose() : save.mutate({ name, values, old: variable && first.based }, { onSuccess: onClose, onError: caught })),
  };
}

/** Adds a variable, or changes what it is in each environment. */
export function VariableSheet({ id, detail, variables, variable, onClose }: AppPage & { variables: Variable[]; variable?: Variable; onClose: () => void }) {
  const environments = detail.application.environments.map((e) => e.name);
  const several = environments.length > 1;
  const { name, setName, drafts, save, dirty, note, put, reason, send } = useDrafted(id, environments, variable, onClose);
  const secrets = useMemo(() => secretsFor(id), [id]);
  const common = drafts[ALL]!;
  const taken = (v: string) => (variables.some((x) => x.name === v) ? `A variable called ${v} already exists.` : "");
  return (
    <Sheet
      open
      title={variable ? `Edit ${variable.name}` : "Add a variable"}
      onClose={onClose}
      dirty={dirty}
      busy={save.isPending}
      onSubmit={send}
      failure={note ?? refusal("The variable was not saved.", save.error)}
      footer={<Buttons onClose={onClose} act={variable ? "Save" : "Add variable"} busy={save.isPending} reason={reason} />}
    >
      {!variable && <TextField label="Name" required missing="Enter a name." max={NAME_MOST} example="ORDER_LIMIT" value={name} onChange={(v) => setName(cleanName(v))} check={(v) => checkName(v) || taken(v)} help="Capital letters, numbers and _." />}
      <RadioField label={several ? "Value for all environments" : "Value"} value={common.kind} onChange={(kind) => put(ALL)({ ...common, kind })} options={several ? [...COMMON, NO_COMMON] : COMMON} />
      <ValueBody draft={common} onChange={put(ALL)} secrets={secrets} />
      {several && environments.map((e) => (
        <div key={e} role="group" aria-label={`Value in ${e}`} className="grid grid-cols-[minmax(0,1fr)] gap-2">
          <ListField label={`Value in ${e}`} required value={drafts[e]!.kind} onChange={(kind) => put(e)({ ...drafts[e]!, kind })} options={common.kind === "none" ? ONLY : OWN} />
          <ValueBody draft={drafts[e]!} onChange={put(e)} secrets={secrets} />
        </div>
      ))}
    </Sheet>
  );
}
