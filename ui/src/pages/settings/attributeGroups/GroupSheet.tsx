import { useState } from "react";

import { useSaveGroup, type AlikeName, type CatalogGroup, type GroupInput } from "@/api/admin/hooks/attributeGroups";
import { ATTRIBUTE_KINDS, type AttributeKind } from "@/api/portal/hooks/attributes";
import { KINDS } from "@/components/attributes/attributeFormat";
import { Button } from "@/components/ui/button";
import { SwitchField, ChecksField, RadioField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { sameValue } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import { Alike } from "./Questions";
import { useNamedSave } from "./useNamedSave";
import { EVERY, held, inOrder, listed, VISIBILITY } from "./words";

interface Props {
  /** The one that is changed. Left out for a new one. */
  group?: CatalogGroup;
  version?: string;
  onClose: () => void;
  /** The key of the group. */
  onSaved: (key: string) => void;
  onOpen: (name: AlikeName) => void;
}

const LETTER = /[\p{L}\p{N}]/u;
export const nameProblem = (v: string) => (LETTER.test(v) ? "" : "The name needs at least one letter or number.");

const BLANK: GroupInput = { label: "", description: "", visibility: "readers", kinds: ["project"], on_every_project: false, on_every_epic: false, on_every_work_item: false };
const draftOf = (g?: CatalogGroup): GroupInput => (g ? { label: g.label, description: g.description, visibility: g.visibility, kinds: g.kinds, on_every_project: Boolean(g.on_every_project), on_every_epic: Boolean(g.on_every_epic), on_every_work_item: Boolean(g.on_every_work_item) } : BLANK);

/** Where a group can be on all of a kind, and who decides it elsewhere. */
const ALL_OF = [
  { kind: "project", label: "Add to every project", help: "If this is off, a Lead can add the group to individual projects." },
  { kind: "epic", label: "Add to every epic", help: "If this is off, a Lead can turn the group on for the epics of a project." },
  { kind: "work_item", label: "Add to every work item", help: "If this is off, a Lead can turn the group on for the work items of a project." },
] as const;

/** Only what a kind the group is available for says. */
const everyOf = (d: GroupInput) => Object.fromEntries(ALL_OF.map(({ kind }) => [EVERY[kind], d.kinds.includes(kind) && d[EVERY[kind]]]));

const seenBy = (kind: AttributeKind) => KINDS[kind].readers.charAt(0).toLowerCase() + KINDS[kind].readers.slice(1);
const EVERYONE: AttributeKind[] = ["application", "automation"];

/** A group: its name, and which work can carry it. */
export function GroupSheet({ group, version, onClose, onSaved, onOpen }: Props) {
  const [start] = useState(() => draftOf(group));
  const [draft, setDraft] = useState(start);
  const put = useSaveGroup();
  const { send, busy, failure, alike, back } = useNamedSave({ group: group?.key, version, taken: "A group with this name already exists." });
  const set = (part: Partial<GroupInput>) => setDraft({ ...draft, ...part });
  const label = draft.label.trim();
  const submit = async (isNew = false) => {
    const input = { ...draft, label, description: draft.description.trim(), ...everyOf(draft), ...(isNew ? { new: true } : {}) };
    const saved = await send((v) => put.mutateAsync({ key: group?.key, version: v, input }));
    if (!saved) return;
    toast({ text: group ? `${label} was saved` : `${label} was added. You can now add attributes` });
    onSaved(saved.key);
  };
  return (
    <>
      <Sheet
        open
        kind="side"
        onClose={onClose}
        title={group ? "Edit group" : "Add group"}
        about={group?.label}
        dirty={!sameValue(draft, start)}
        busy={busy}
        failure={failure}
        onSubmit={() => void submit()}
        footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && (group ? "Saving…" : "Adding…")}>{group ? "Save" : "Add"}</Button></>}
      >
        <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
          <TextField label="Name" required missing="Enter a name." max={80} example="Client project" check={nameProblem} value={draft.label} onChange={(v) => set({ label: v })} />
          <TextAreaField label="Description" rows={2} max={500} help="Shown when people add the group to an item." value={draft.description} onChange={(description) => set({ description })} />
          <ChecksField
            label="Available for"
            required
            value={draft.kinds}
            onChange={(kinds) => set({ kinds: inOrder(kinds) })}
            options={ATTRIBUTE_KINDS.map((k) => ({ value: k, label: KINDS[k].many, help: `Visible to: ${seenBy(k)}${group?.uses?.[k] ? `. Filled in on ${sayCount(group.uses[k])}` : ""}` }))}
          />
          <WhereNotes kinds={draft.kinds} group={group} />
          {ALL_OF.filter(({ kind }) => draft.kinds.includes(kind)).map(({ kind, label, help }) => <SwitchField key={kind} label={label} help={help} value={draft[EVERY[kind]]} onChange={(on) => set({ [EVERY[kind]]: on })} />)}
          <RadioField label="Default visibility of new attributes" value={draft.visibility} onChange={(visibility) => set({ visibility })} options={[...VISIBILITY]} />
        </div>
      </Sheet>
      {alike && <Alike names={alike} typed={label} renamed={Boolean(group)} busy={busy} onOpen={onOpen} onNew={() => void submit(true)} onBack={back} />}
    </>
  );
}

/** What choosing or leaving out a kind of work does. */
function WhereNotes({ kinds, group }: { kinds: AttributeKind[]; group?: CatalogGroup }) {
  const gone = (group?.kinds ?? []).filter((k) => !kinds.includes(k) && group!.uses?.[k]);
  const items = gone.reduce((sum, k) => sum + group!.uses![k]!, 0);
  return (
    <>
      {kinds.some((k) => EVERYONE.includes(k)) && <Note><b>Everyone who is signed in can see applications and automations.</b> Limit sensitive fields, such as a rate or a phone number, to managers.</Note>}
      {gone.length > 0 && <Note tone="warn"><b>{listed(gone.map((k) => held(group!.uses![k]!, [k])))} {items === 1 ? "has" : "have"} values.</b> The values are kept but no longer shown there.</Note>}
    </>
  );
}
