import { useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Tag } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { describeFolder, dropFolder, makeFolder, moveFolder, type LibraryScope } from "@/api/portal/hooks/fileActions";
import { againFiles } from "@/api/portal/hooks/resourceList";
import type { IndexPolicy } from "@/api/resources/types";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { PickSource } from "@/lib/picker";
import { compareNames } from "@/lib/sortByName";
import { useSending } from "@/lib/useSending";
import { plural } from "@/lib/values";
import type { Partly } from "@/pages/assets/list/partly";
import { useTagSource } from "@/pages/assets/parts/tagSource";
import { folderName } from "../parts/pathRules";
import { useApplyFiles } from "./changing";
import { filesOf, foldersIn, reached, sayItems, type FolderItem, type Kept } from "./items";
import { joinPath, nameOf, parentOf } from "./place";

export interface FormProps {
  items: Kept[];
  /** Under what id the reader's own library is kept. */
  mine: string;
  scope: (library: string) => LibraryScope;
  onClose: () => void;
  onDone: (applied: string[], left: Partly<Kept> | null) => void;
}

export function FormSheet({ title, about, act, doing, state, dirty, reason, onClose, onSubmit, children }: {
  title: string;
  about?: ReactNode;
  act: string;
  doing: string;
  state: { busy: boolean; failure: string };
  dirty: boolean;
  /** Why it cannot be sent as it is. */
  reason?: string;
  onClose: () => void;
  onSubmit: () => void;
  children: ReactNode;
}) {
  return (
    <Sheet
      open
      onClose={onClose}
      kind="small"
      title={title}
      about={about}
      dirty={dirty}
      busy={state.busy}
      failure={state.failure && <Note tone="error">{state.failure}</Note>}
      onSubmit={onSubmit}
      footer={<><Button type="button" variant="outline" disabled={state.busy} onClick={onClose}>Cancel</Button><Button type="submit" reason={reason} busy={state.busy && doing}>{act}</Button></>}
    >
      {children}
    </Sheet>
  );
}

/** A folder's name as it is typed, with the name it gets. */
function FolderNameField({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const tidy = folderName(value);
  return (
    <div className="grid gap-1">
      <TextField label="Name" required example="contracts" help="Small letters, digits and hyphens, up to 31." value={value} onChange={onChange} check={(v) => (folderName(v) ? "" : "Use at least one letter or digit from A to Z or 0 to 9.")} />
      {tidy && tidy !== value && <p role="status" className="text-xs text-muted-foreground">It is called <b>{tidy}</b> in the list.</p>}
    </div>
  );
}

/** Makes a folder in the one that is shown. */
export function NewFolderSheet({ library, path, inside, scope, onClose, onMade }: { library: string; path: string; /** What the folder around it is called. */ inside: string; scope: (library: string) => LibraryScope; onClose: () => void; onMade: (path: string) => void }) {
  const qc = useQueryClient();
  const [name, setName] = useState("");
  const [purpose, setPurpose] = useState("");
  const state = useSending("The folder was not created");
  const at = joinPath(path, folderName(name));
  const send = async () => {
    await makeFolder(scope(library), at);
    if (purpose.trim()) await describeFolder(scope(library), at, purpose.trim());
  };
  const done = () => {
    againFiles(qc);
    toastWithUndo(`Folder “${nameOf(at)}” created`, () => dropFolder(scope(library), at), () => againFiles(qc));
    onMade(at);
  };
  return (
    <FormSheet title="New folder" about={`In “${inside}”`} act="Create folder" doing="Creating…" state={state} dirty={name !== "" || purpose !== ""} onClose={onClose} onSubmit={() => state.run(send, { onDone: done })}>
      <FolderNameField value={name} onChange={setName} />
      <TextAreaField label="Purpose" help="Shown at the top of the folder. Assistants use it to choose the right folder for a file." max={2000} rows={2} value={purpose} onChange={setPurpose} />
    </FormSheet>
  );
}

/** Another name for a folder, and what it is for. */
export function EditFolderSheet({ item: { row }, scope, onClose, onRenamed }: { item: FolderItem; scope: (library: string) => LibraryScope; onClose: () => void; onRenamed: (path: string) => void }) {
  const qc = useQueryClient();
  const [name, setName] = useState(row.name);
  const [purpose, setPurpose] = useState(row.description ?? "");
  const state = useSending("It was not saved");
  const at = scope(row.library);
  const to = joinPath(parentOf(row.path), folderName(name));
  const rename = { ...at, from: row.path, to };
  const describe = (path: string, text: string) => describeFolder(at, path, text);
  const send = async () => {
    if (purpose.trim() !== (row.description ?? "")) await describe(row.path, purpose.trim());
    if (to !== row.path) await moveFolder(rename);
  };
  const undo = async () => {
    if (to !== row.path) await moveFolder({ ...rename, from: to, to: row.path });
    if (purpose.trim() !== (row.description ?? "")) await describe(row.path, row.description ?? "");
  };
  const done = () => {
    againFiles(qc);
    toastWithUndo("Saved", undo, () => againFiles(qc));
    onRenamed(to);
  };
  return (
    <FormSheet title="Name and description" about={`The folder “${row.name}”`} act="Save" doing="Saving…" state={state} dirty={name !== row.name || purpose !== (row.description ?? "")} onClose={onClose} onSubmit={() => state.run(send, { onDone: done })}>
      <FolderNameField value={name} onChange={setName} />
      <TextAreaField label="Description" help="Describe the purpose of the folder. The description appears at the top of the folder." max={2000} rows={4} value={purpose} onChange={setPurpose} />
    </FormSheet>
  );
}

export const SEARCH_CHOICES = [
  { value: "full" as const, label: "File contents, name, description and tags" },
  { value: "metadata" as const, label: "Name, description and tags only" },
  { value: "none" as const, label: "Folder only", help: "Search does not find the file. People can still open it from its folder." },
];
export const IncludeField = <V extends IndexPolicy | "">({ value, onChange, options }: { value: V; onChange: (value: V) => void; options: { value: V; label: string; help?: string }[] }) =>
  <RadioField label="Include in search" value={value} onChange={onChange} options={options} />;

const tagsSaid = (tags: string[]) => (tags.length === 1 ? `Tag “${tags[0]}”` : plural(tags.length, "tag"));

/** Adds tags to files, and to every file in the folders. */
export function AddTagsSheet({ items, mine, scope, onClose, onDone }: FormProps) {
  const [tags, setTags] = useState<string[]>([]);
  const source = useTagSource();
  const state = useApplyFiles(items, { mine, scope, onDone });
  const inside = foldersIn(items).length;
  return (
    <FormSheet title={`Add tags to ${sayItems(items)}`} act="Add tags" doing="Adding…" state={state} dirty={tags.length > 0} onClose={onClose} onSubmit={() => state.run({ does: "files", bulk: { action: "add_tags", tags } }, { done: (what) => `${tagsSaid(tags)} added to ${what}`, did: "changed" })}>
      <PickManyField label="Tags" required missing="Choose at least one tag." help="Choose an existing tag or type a new one. A file can have 20." max={20} source={source} value={tags} onChange={setTags} />
      <p className="text-muted-foreground">{inside ? `To every file in the ${inside === 1 ? "folder" : "folders"} too: ${plural(reached(items), "file")} in all. ` : ""}Existing tags are kept.</p>
    </FormSheet>
  );
}

/** Takes tags off files. Only the tags they have are offered. */
export function RemoveTagsSheet({ items, mine, scope, onClose, onDone }: FormProps) {
  const [tags, setTags] = useState<string[]>([]);
  const files = filesOf(items);
  const count = (t: string) => files.filter((f) => f.tags.includes(t)).length;
  const all = [...new Set(files.flatMap((f) => f.tags))].sort((a, b) => count(b) - count(a) || compareNames(a, b));
  const on = items.filter((i) => i.kind === "file" && i.row.tags.some((t) => tags.includes(t)));
  const state = useApplyFiles(on, { mine, scope, onDone });
  const source: PickSource = { word: ["tag", "tags"], placeholder: "Search their tags", items: all.map((t) => ({ id: t, name: t, icon: Tag, detail: items.length === 1 ? undefined : `On ${plural(count(t), "file")}` })) };
  return (
    <FormSheet title={`Remove tags from ${sayItems(items)}`} act="Remove" doing="Removing…" state={state} dirty={tags.length > 0} onClose={onClose} onSubmit={() => state.run({ does: "files", bulk: { action: "remove_tags", tags } }, { done: (what) => `${tagsSaid(tags)} removed from ${what}`, did: "changed" })}>
      <PickManyField label="Tags" required missing="Choose at least one tag." source={source} value={tags} onChange={setTags} />
    </FormSheet>
  );
}
