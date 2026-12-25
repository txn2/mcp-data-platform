import { useState } from "react";

import { refusedField } from "@/api/changes";
import { changeGroup, createGroup, useChangeGroups, useGroupNameFree, type GroupFields } from "@/api/prompts/collections";
import type { PromptGroup } from "@/api/prompts/types";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { askPrompts } from "@/api/prompts/prompts";
import { quoted } from "../parts/words";

const EMPTY: PromptGroup = { id: "", name: "", description: "", created_by: "", prompt_count: 0, base_version: "" };
const FIELDS: { label: string; key: "name" | "description" }[] = [{ label: "Name", key: "name" }, { label: "Description", key: "description" }];

async function readGroup(id: string): Promise<PromptGroup> {
  const { data } = await askPrompts<{ data: PromptGroup[] }>("/prompt-collections");
  return data.find((g) => g.id === id) ?? EMPTY;
}

/** What is typed, whether the name is free, and saving it. */
function useGroupForm(was: PromptGroup, onClose: () => void) {
  const isNew = was.id === "";
  const [draft, setDraft] = useState<GroupFields>({ name: was.name, description: was.description });
  const first = useSavedFirst({
    start: { group: was, version: was.base_version },
    read: async () => {
      const group = await readGroup(was.id);
      return { group, version: group.base_version };
    },
    differ: (before, now) => FIELDS.filter(({ key }) => before.group[key] !== now.group[key]).map(({ label, key }) => ({ label, theirs: now.group[key] || "Empty" })),
    onTheirs: ({ group: theirs }) => setDraft({ name: theirs.name, description: theirs.description }),
  });
  const save = useChangeGroups((fields: GroupFields) => (isNew ? createGroup(fields) : changeGroup(first.based.group, fields)));
  const change = (next: Partial<GroupFields>) => {
    setDraft({ ...draft, ...next });
    if (save.isError) save.reset();
  };
  const submit = () => save.mutate({ name: draft.name.trim(), description: draft.description.trim() }, {
    onSuccess: (made) => {
      toast({ text: isNew ? `${quoted(made.name)} is created. Move prompts into it from their list.` : "The collection is saved" });
      onClose();
    },
    onError: (e) => void first.caught(e).then((clash) => clash && save.reset()),
  });
  const refused = refusedField(save.error) === "name" ? save.error?.message : undefined;
  const failure = save.error && !refused ? `The collection was not saved: ${save.error.message}` : undefined;
  return { isNew, draft, change, submit, busy: save.isPending, refused, clash: first.note, failure, dirty: draft.name !== was.name || draft.description !== was.description };
}

/** Makes a collection, or changes the name and the description of one. */
export function GroupSheet({ group = EMPTY, onClose }: { group?: PromptGroup; onClose: () => void }) {
  const { isNew, draft, change, submit, busy, refused, clash, failure, dirty } = useGroupForm(group, onClose);
  const free = useGroupNameFree(useDebounced(draft.name.trim(), 250), group.id).data;
  return (
    <Sheet
      open
      kind="small"
      title={isNew ? "New collection" : "Change the collection"}
      onClose={onClose}
      dirty={dirty}
      busy={busy}
      onSubmit={submit}
      failure={clash ?? failure}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={clash ? "Choose first which values to keep." : undefined} busy={busy && "Saving…"}>{isNew ? "Create the collection" : "Save"}</Button></>}
    >
      <TextField label="Name" required missing="Type a name." max={128} example="Weekly reporting" value={draft.name} onChange={(name) => change({ name })} check={() => (free?.available === false ? (free.reason ?? "") : "")} error={refused} />
      <TextAreaField label="Description" rows={3} max={2000} help="What belongs in it. People see this above its prompts." value={draft.description} onChange={(description) => change({ description })} />
    </Sheet>
  );
}
