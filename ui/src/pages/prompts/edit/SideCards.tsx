import { Folder, Tag } from "lucide-react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { CheckField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { TextField } from "@/components/ui/text-field";
import { plural } from "@/lib/values";
import { fileHelp, fileSource } from "../parts/fileSource";
import { useGroupSource } from "../parts/useGroupSource";
import { useWordSources } from "../parts/useWordSources";
import type { About, PromptWriting } from "./usePromptWriting";

const MOST_TAGS = 20;

/** What the list finds the prompt by. */
export function FindingCard({ about, writing: { value, change, refused } }: { about: About; writing: PromptWriting }) {
  const words = useWordSources(about.admin);
  const groups = useGroupSource();
  const over = value.tags.length - MOST_TAGS;
  return (
    <SectionCard title="Finding it">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <PickOneField label="Collection" source={groups} value={value.group || null} known={value.group ? [{ id: value.group, name: value.groupName, icon: Folder }] : []} onChange={(id, item) => change({ group: id ?? "", groupName: item?.name ?? "" })} error={refused("collection_id")} />
        <PickManyField label="Tags" source={words.tags} value={value.tags} known={value.tags.map((t) => ({ id: t, name: t, icon: Tag }))} onChange={(tags) => change({ tags })} error={over > 0 ? `Take ${plural(over, "tag")} out. A prompt can have ${MOST_TAGS}.` : refused("tags")} />
        <PickOneField label="Category" source={words.categories} value={value.category || null} known={value.category ? [{ id: value.category, name: value.category, icon: Folder }] : []} onChange={(id) => change({ category: id ?? "" })} error={refused("category")} />
      </div>
    </SectionCard>
  );
}

export function FilesCard({ about, writing: { value, change, refused } }: { about: About; writing: PromptWriting }) {
  return (
    <SectionCard title="Files">
      {about.saved
        ? <p className="text-muted-foreground">You attach and remove files on the page of the prompt.</p>
        : <PickManyField label="Files that go with it" help={fileHelp(value.scope)} source={fileSource({ scope: value.scope, personas: value.personas, attached: [] })} value={value.files.map((f) => f.id)} known={value.files} onChange={(_, items) => change({ files: items.map(({ id, name }) => ({ id, name })) })} error={refused("files")} />}
    </SectionCard>
  );
}

/** What stands in the list of versions, and whether the new text can be used at once. */
export function ChangeCard({ about: { saved, admin }, writing: { value, change, refused } }: { about: About; writing: PromptWriting }) {
  if (!saved) return null;
  return (
    <SectionCard title="Your change">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <TextField label="What did you change?" max={300} help="It stands in the list of versions." value={value.note} onChange={(note) => change({ note })} error={refused("note")} />
        {admin && saved.library && value.scope !== "personal" && <CheckField label="Approve the new text now" help="Without this, another administrator can read it first." value={value.approve} onChange={(approve) => change({ approve })} />}
      </div>
    </SectionCard>
  );
}
