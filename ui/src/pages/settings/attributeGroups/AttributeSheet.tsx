import { useState } from "react";

import { useSaveAttribute, type AlikeName, type CatalogGroup } from "@/api/admin/hooks/attributeGroups";
import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import { LABELED_TYPES, SEVERAL_TYPES } from "@/components/attributes/attributeFormat";
import { Button } from "@/components/ui/button";
import { SwitchField, ListField, RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { sameValue } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { nameProblem } from "./GroupSheet";
import { draftOf, inputOf, isNumber, type Draft } from "./attributeDraft";
import { sayLosses } from "./optionDrafts";
import { Options } from "./Options";
import { Alike, Losses } from "./Questions";
import { useNamedSave } from "./useNamedSave";
import { CURRENCIES, held, typeOf, TYPES, VISIBILITY } from "./words";

interface Props {
  group: CatalogGroup;
  /** The one that is changed. Left out for a new one. */
  attribute?: AttributeDefinition;
  /** The version of the group. */
  version?: string;
  onClose: () => void;
  onSaved: (key: string) => void;
  onOpen: (name: AlikeName) => void;
}

/** One detail: its name, what it holds, and who sees it. */
export function AttributeSheet({ group, attribute: a, version, onClose, onSaved, onOpen }: Props) {
  const [start] = useState(() => draftOf(group, a));
  const [draft, setDraft] = useState(start);
  const [losses, setLosses] = useState<string[]>([]);
  const put = useSaveAttribute();
  const { send, busy, failure, alike, back } = useNamedSave({ group: group.key, version, taken: "An attribute with this name already exists." });
  const set = (part: Partial<Draft>) => setDraft({ ...draft, ...part });
  const label = draft.label.trim();
  const save = async (isNew = false) => {
    const input = { ...inputOf(draft), ...(isNew ? { new: true } : {}) };
    const saved = await send((v) => put.mutateAsync({ group: group.key, key: a?.key, version: v, input }));
    setLosses([]);
    if (!saved) return;
    toast({ text: `${label} was ${a ? "saved" : "added"}` });
    onSaved(saved.key);
  };
  const submit = () => {
    const says = a && draft.type === "choice" ? sayLosses(draft.options, a.options ?? [], (n) => held(n, group.kinds)) : [];
    if (says.length) setLosses(says);
    else void save();
  };
  const [title, act] = a ? ["Edit attribute", "Save"] : ["Add attribute", "Add"];
  return (
    <>
      <Sheet
        open
        kind="side"
        onClose={onClose}
        title={title}
        about={`In ${group.label}`}
        dirty={!sameValue(draft, start)}
        busy={busy}
        failure={failure}
        onSubmit={submit}
        footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>{act}</Button></>}
      >
        <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
          <TextField label="Name" required missing="Enter a name." max={80} example="Billing code" check={nameProblem} value={draft.label} onChange={(v) => set({ label: v })} />
          <TypeField draft={draft} set={set} group={group} uses={a?.uses ?? 0} />
          {draft.type === "choice" && <Options options={draft.options} onChange={(options) => set({ options })} />}
          <TypeSettings draft={draft} set={set} />
          <TextField label="Help text" max={300} help="Shown next to the field." value={draft.help} onChange={(help) => set({ help })} />
          <RadioField label="Visible to" value={draft.visibility} onChange={(visibility) => set({ visibility })} options={[...VISIBILITY]} />
          <SwitchField label="Required" help="An empty field is marked “Missing”. People can still save." value={draft.required} onChange={(required) => set({ required })} />
          <SwitchField label="Show as a column in lists" help="Adds a column to the lists of projects and other work, and a line to the cards of a board." value={draft.show_in_lists} onChange={(show_in_lists) => set({ show_in_lists })} />
        </div>
      </Sheet>
      {losses.length > 0 && !alike && <Losses says={losses} busy={busy} onSave={() => void save()} onBack={() => setLosses([])} />}
      {alike && <Alike names={alike} typed={typedOf(alike, draft)} renamed={Boolean(a)} busy={busy} onOpen={onOpen} onNew={() => void save(true)} onBack={back} />}
    </>
  );
}

/** The name that looks like another one: the attribute's own, or those of its new options. */
const typedOf = (alike: AlikeName[], draft: Draft) => (alike.some((n) => n.option) ? draft.options.filter((o) => !o.key && o.label.trim()).map((o) => o.label.trim()).join(", ") : draft.label.trim());

interface PartProps {
  draft: Draft;
  set: (part: Partial<Draft>) => void;
}

function TypeField({ draft, set, group, uses }: PartProps & { group: CatalogGroup; uses: number }) {
  if (uses > 0) {
    return (
      <div className="grid gap-0.5">
        <span className="font-semibold">Type</span>
        <span>{typeOf(draft.type).label}</span>
        <span className="text-xs text-muted-foreground">{held(uses, group.kinds)} {uses === 1 ? "has" : "have"} a value, so the type cannot be changed.</span>
      </div>
    );
  }
  return <ListField label="Type" required value={draft.type} onChange={(type) => set({ type })} options={TYPES.map(({ value, label }) => ({ value, label }))} help={typeOf(draft.type).help} />;
}

/** What only some types have. */
function TypeSettings({ draft, set }: PartProps) {
  const { type } = draft;
  if (isNumber(type) || type === "money") return <NumberSettings draft={draft} set={set} />;
  if (!SEVERAL_TYPES.includes(type)) return null;
  return <SwitchField label="Allow multiple values" help={LABELED_TYPES.includes(type) ? "Each value can have a label, such as Mobile or Office." : undefined} value={draft.multiple} onChange={(multiple) => set({ multiple })} />;
}

/** The unit of a number, or the currency an amount starts with. Nothing for another type. */
export function NumberSettings({ draft, set }: PartProps) {
  const { type } = draft;
  if (isNumber(type)) return <TextField label="Unit" max={20} example="m²" help="Shown after the number." value={draft.unit} onChange={(unit) => set({ unit })} />;
  if (type === "money") {
    const known = draft.currency && !CURRENCIES.some((c) => c.id === draft.currency) ? [{ id: draft.currency, name: draft.currency }] : undefined;
    const accept = (text: string) => (/^[a-z]{3}$/i.test(text.trim()) ? { id: text.trim().toUpperCase(), name: text.trim().toUpperCase() } : null);
    return <PickOneField label="Default currency" help="People can choose a different one." source={{ word: ["currency", "currencies"], placeholder: "Search currencies", items: CURRENCIES, accept, hint: "For other currencies, enter the three-letter code." }} known={known} value={draft.currency || null} onChange={(currency) => set({ currency: currency ?? "" })} />;
  }
  return null;
}
