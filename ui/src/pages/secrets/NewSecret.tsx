import * as React from "react";

import { useNewSecret, useSecretNameTaken, type NewSecretInput } from "@/api/admin/hooks/secrets";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { LimitFields, limitOf, personasOf, type Limit } from "./LimitFields";
import { DESTINATIONS } from "./sources";
import { kindOf, noValue, ShapeField, ValueFields, valueInput, type ValueDraft } from "./ValueFields";

interface Draft {
  name: string;
  description: string;
  when: "now" | "later";
  value: ValueDraft;
  connections: string[];
  limit: Limit;
}

/** Why a name cannot be one, before the server is asked. */
export function wrongName(name: string): string {
  const text = name.trim();
  if (text === "" || /^[a-z0-9][a-z0-9_.-]*$/.test(text)) return "";
  if (/[A-Z]/.test(text)) return "Use lowercase letters only.";
  if (/\s/.test(text)) return "A name cannot contain spaces. Use - instead.";
  return "Use only a to z, 0 to 9 and - . _ and start with a letter or a number.";
}

const inputOf = (d: Draft): NewSecretInput => ({
  name: d.name.trim(),
  description: d.description.trim(),
  allow_connections: d.connections,
  allow_personas: personasOf(d.limit, d.connections),
  ...(d.when === "later" ? { kind: kindOf(d.value), waiting: true } : valueInput(d.value)),
});

/** A new secret. With a name, it is one that something already asks for. */
export function NewSecret({ name = "", kind = "value", onClose, onSaved }: { name?: string; kind?: "value" | "totp"; onClose: () => void; onSaved: (name: string) => void }) {
  const [start] = React.useState<Draft>(() => ({ name, description: "", when: "now", value: noValue(kind), connections: [], limit: limitOf([]) }));
  const [d, setD] = React.useState(start);
  const save = useNewSecret();
  const taken = useSecretNameTaken(useDebounced(wrongName(d.name) ? "" : d.name.trim(), 300));
  const set = (part: Partial<Draft>) => setD({ ...d, ...part });
  const later = d.when === "later";
  const submit = () => {
    const body = inputOf(d);
    save.mutate(body, { onSuccess: () => { toast({ text: later ? "Secret saved. It has no value yet." : "Secret saved" }); onSaved(body.name); } });
  };
  return (
    <Sheet
      open
      title="New secret"
      onClose={onClose}
      dirty={d !== start}
      busy={save.isPending}
      onSubmit={submit}
      failure={save.error && `The secret could not be saved: ${save.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"}>{later ? "Save without a value" : "Save"}</Button></>}
    >
      <TextField label="Name" required code max={63} example="shop-key" help="Connections and automations refer to the secret by this name. Use only lowercase letters, numbers and - . _. The name cannot be changed later." value={d.name} onChange={(next) => set({ name: next })} check={wrongName} error={taken} />
      <TextAreaField label="Description" max={1000} example="API key of the web shop, from its API settings" help="What the secret is for and where the value comes from, so that someone else can replace it." value={d.description} onChange={(description) => set({ description })} />
      <ShapeField d={d.value} onChange={(value) => set({ value })} />
      <SegmentField label="Enter the value" value={d.when} onChange={(when) => set({ when })} options={[{ value: "now", label: "Now" }, { value: "later", label: "Later" }]} help={later && "Connections can already refer to the name. Their calls fail until the value is entered."} />
      {!later && <ValueFields d={d.value} onChange={(value) => set({ value })} isNew />}
      <PickManyField label="Allowed destinations" required missing="Choose at least one connection." source={DESTINATIONS} help="The secret is sent only to these destinations. Requests to any other destination are rejected." value={d.connections} onChange={(connections) => set({ connections })} />
      <LimitFields value={d.limit} onChange={(limit) => set({ limit })} connections={d.connections} />
    </Sheet>
  );
}
