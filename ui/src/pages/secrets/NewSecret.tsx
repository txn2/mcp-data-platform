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
  if (/[A-Z]/.test(text)) return "Use lower case letters only.";
  if (/\s/.test(text)) return "A name has no spaces. Use - instead.";
  return "Use only a to z, 0 to 9 and - . _ and begin with a letter or a number.";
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
    save.mutate(body, { onSuccess: () => { toast({ text: later ? "The secret is saved. It has no value yet." : "The secret is saved" }); onSaved(body.name); } });
  };
  return (
    <Sheet
      open
      title="New secret"
      onClose={onClose}
      dirty={d !== start}
      busy={save.isPending}
      onSubmit={submit}
      failure={save.error && `The secret was not saved: ${save.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"}>{later ? "Save without a value" : "Save the secret"}</Button></>}
    >
      <TextField label="Name" required code max={63} example="shop-key" help="Connections and automations use this name. Lower case letters, numbers and - . _ only. It cannot be changed later." value={d.name} onChange={(next) => set({ name: next })} check={wrongName} error={taken} />
      <TextAreaField label="What it is" max={1000} example="Key of the web shop, from its settings under API" help="Also where the value comes from, so that someone else can replace it." value={d.description} onChange={(description) => set({ description })} />
      <ShapeField d={d.value} onChange={(value) => set({ value })} />
      <SegmentField label="When to enter it" value={d.when} onChange={(when) => set({ when })} options={[{ value: "now", label: "Now" }, { value: "later", label: "Later" }]} help={later && "Connections can use the name already. Their calls are refused until someone enters the value."} />
      {!later && <ValueFields d={d.value} onChange={(value) => set({ value })} isNew />}
      <PickManyField label="Where it may be sent" required missing="Choose at least one connection." source={DESTINATIONS} help="It is sent only through these connections. A request to any other one is refused." value={d.connections} onChange={(connections) => set({ connections })} />
      <LimitFields value={d.limit} onChange={(limit) => set({ limit })} connections={d.connections} />
    </Sheet>
  );
}
