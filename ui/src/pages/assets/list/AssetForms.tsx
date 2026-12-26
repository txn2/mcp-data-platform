import { useState, type ReactNode } from "react";
import { FolderOpen, FolderPlus, Tag } from "lucide-react";

import { findCollections, useCollectionPage, type CollectionRow } from "@/api/portal/hooks/collectionList";
import type { AssetBulk, AssetRow } from "@/api/portal/hooks/assetList";
import { useCreateCollection } from "@/api/portal/hooks";
import type { AssetStatusValue } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { LoadingRows, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { compareNames } from "@/lib/sortByName";
import { plural } from "@/lib/values";
import { useTagSource } from "../parts/tagSource";
import { nameOrCount, quoted, STATUS } from "../parts/words";
import { useApply } from "./doing";
import type { Partly, Said } from "./partly";

export interface FormProps {
  items: AssetRow[];
  onClose: () => void;
  onDone: (applied: string[], left: Partly<AssetRow> | null) => void;
}

/** Said before pressing, so that the result is no surprise. */
function ViewOnly({ items }: { items: AssetRow[] }) {
  const n = items.filter((a) => !a.may_change).length;
  if (n === 0) return null;
  if (n === items.length) return <Note tone="warn" title={n === 1 ? "You cannot change this asset." : "You cannot change these assets."}>You have view-only access.</Note>;
  return <p className="text-muted-foreground">{plural(n, "asset")} will not change. You have view-only access to {n === 1 ? "it" : "them"}.</p>;
}

function FormSheet({ title, items, act, doing, state, dirty, onClose, onSubmit, children }: {
  title: string;
  items: AssetRow[];
  act: string;
  doing: string;
  state: { busy: boolean; failure: string };
  dirty: boolean;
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
      about={nameOrCount(items)}
      dirty={dirty}
      busy={state.busy}
      failure={state.failure && <Note tone="error">{state.failure}</Note>}
      onSubmit={onSubmit}
      footer={<><Button type="button" variant="outline" disabled={state.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={state.busy && doing}>{act}</Button></>}
    >
      {children}
    </Sheet>
  );
}

const tagsSaid = (tags: string[]) => (tags.length === 1 ? quoted(tags[0]!) : plural(tags.length, "tag"));

/** Adds tags to one asset or many. */
export function AddTagsSheet({ items, onClose, onDone }: FormProps) {
  const [tags, setTags] = useState<string[]>([]);
  const source = useTagSource();
  const state = useApply(items, onDone);
  return (
    <FormSheet title="Add tags" items={items} act="Add" doing="Adding…" state={state} dirty={tags.length > 0} onClose={onClose} onSubmit={() => state.run({ action: "add_tags", tags }, { done: (what) => `${tagsSaid(tags)} added to ${what}`, did: "changed" })}>
      <ViewOnly items={items} />
      <PickManyField label="Tags" required missing="Choose a tag, or type a new one." max={20} source={source} value={tags} onChange={setTags} />
    </FormSheet>
  );
}

/** The tags of these assets, and on how many of them each is. */
function tagsOn(items: AssetRow[]): PickItem[] {
  const on = new Map<string, number>();
  for (const a of items) for (const t of a.tags) on.set(t, (on.get(t) ?? 0) + 1);
  const said = (n: number) => (n === items.length ? `On all ${plural(n, "asset")}` : `On ${plural(n, "asset")}`);
  return [...on].sort((a, b) => b[1] - a[1] || compareNames(a[0], b[0])).map(([t, n]) => ({ id: t, name: t, icon: Tag, detail: items.length === 1 ? undefined : said(n) }));
}

/** Takes tags off one asset or many. Only the tags they have are offered. */
export function RemoveTagsSheet({ items, onClose, onDone }: FormProps) {
  const [tags, setTags] = useState<string[]>([]);
  const on = items.filter((a) => a.tags.some((t) => tags.includes(t)));
  const state = useApply(on, onDone);
  const source: PickSource = { word: ["tag", "tags"], placeholder: "Search their tags", items: tagsOn(items) };
  return (
    <FormSheet title="Remove tags" items={items} act="Remove" doing="Removing…" state={state} dirty={tags.length > 0} onClose={onClose} onSubmit={() => state.run({ action: "remove_tags", tags }, { done: (what) => `${tagsSaid(tags)} removed from ${what}`, did: "changed" })}>
      <ViewOnly items={items} />
      <PickManyField label="Tags" required missing="Choose a tag." source={source} value={tags} onChange={setTags} />
    </FormSheet>
  );
}

const STATUS_HELP: Record<AssetStatusValue | "none", string> = {
  published: "Finished and ready to use.",
  draft: "Not finished. The status appears next to the asset’s name.",
  deprecated: "Marked as replaced. People can still open it.",
  none: "No status label is shown.",
};
const STATUSES = (["published", "draft", "deprecated", "none"] as const).map((value) => ({ value, label: STATUS[value].word, help: STATUS_HELP[value] }));

/** The status they all have, to start from. */
const startStatus = (items: AssetRow[]): { value: AssetStatusValue | "none"; note: string } => {
  const [first] = items;
  const value = first?.status?.value ?? "none";
  if (items.every((a) => (a.status?.value ?? "none") === value)) return { value, note: items.length === 1 ? (first?.status?.note ?? "") : "" };
  return { value: "published", note: "" };
};

export function SetStatusSheet({ items, onClose, onDone }: FormProps) {
  const start = startStatus(items);
  const [value, setValue] = useState<AssetStatusValue | "none">(start.value);
  const [note, setNote] = useState(start.note);
  const state = useApply(items, onDone);
  const save = () => {
    const change: AssetBulk = value === "none" ? { action: "clear_status" } : { action: "set_status", status: value, ...(value === "deprecated" && note.trim() && { note: note.trim() }) };
    const said: Said = { did: "changed", done: (what) => (value === "none" ? `Status removed from ${what}` : `Status of ${what} set to ${STATUS[value].word}`) };
    state.run(change, said);
  };
  return (
    <FormSheet title="Set the status" items={items} act="Set" doing="Setting…" state={state} dirty={value !== start.value || note !== start.note} onClose={onClose} onSubmit={save}>
      <ViewOnly items={items} />
      <RadioField label="Status" value={value} onChange={setValue} options={STATUSES} />
      {value === "deprecated" && <TextAreaField label="Replacement or reason" help="Shown at the top of the asset." max={500} value={note} onChange={setNote} />}
    </FormSheet>
  );
}

/** Marks assets as outdated, with what to use now or why. */
export function OutdatedSheet({ items, onClose, onDone }: FormProps) {
  const [note, setNote] = useState("");
  const state = useApply(items, onDone);
  const many = items.length > 1;
  const save = () => state.run({ action: "set_status", status: "deprecated", ...(note.trim() && { note: note.trim() }) }, { done: (what) => `${what} marked as outdated`, did: "changed" });
  return (
    <FormSheet title="Mark as outdated" items={items} act="Mark as outdated" doing="Marking…" state={state} dirty={note !== ""} onClose={onClose} onSubmit={save}>
      <p>{many ? "The assets are" : "The asset is"} not moved or deleted. {many ? "They show" : "It shows"} an Outdated label to everyone who opens {many ? "them" : "it"}.</p>
      <ViewOnly items={items} />
      <TextAreaField label="Replacement or reason" help="Shown at the top of the asset." max={500} value={note} onChange={setNote} />
    </FormSheet>
  );
}

const NEW = "new:";

function collectionItem(c: CollectionRow): PickItem {
  const size = [plural(c.assets, "asset"), c.sections > 1 && plural(c.sections, "section")].filter(Boolean).join(", ");
  return { id: c.id, name: c.name, detail: size, icon: FolderOpen, reason: c.may_change ? undefined : "You can view it, but not change it" };
}

const COLLECTIONS: PickSource = {
  word: ["collection", "collections"],
  placeholder: "Search collections you can change",
  search: async (text, signal) => {
    const found = await findCollections(text, signal);
    return { items: found.items.map(collectionItem), total: found.total };
  },
  create: { label: "Create the collection", make: (name) => ({ id: `${NEW}${name}`, name, detail: "A new collection. Only you can open it at first", icon: FolderPlus, fresh: "New" }) },
};

/** Which section of the collection they go to. A collection with one has nothing to ask. */
function SectionField({ collection, value, onChange }: { collection: string; value: string; onChange: (id: string) => void }) {
  const page = useCollectionPage(collection);
  const sections = page.data?.sections ?? [];
  if (page.isPending) return <LoadingRows rows={2} />;
  if (sections.length < 2) return null;
  return <RadioField label="Section" value={value || sections[sections.length - 1]!.id} onChange={onChange} options={sections.map((s) => ({ value: s.id, label: s.title || "No title" }))} />;
}

/** Adds assets to a collection, also to one that is made with it. */
export function AddToCollectionSheet({ items, onClose, onDone }: FormProps) {
  const [to, setTo] = useState<{ id: string; name: string } | null>(null);
  const [section, setSection] = useState("");
  const [refused, setRefused] = useState("");
  const create = useCreateCollection();
  const state = useApply(items, onDone);
  const add = async () => {
    if (!to) return;
    setRefused("");
    try {
      const id = to.id.startsWith(NEW) ? (await create.mutateAsync({ name: to.name })).id : to.id;
      if (id !== to.id) setTo({ id, name: to.name });
      state.run({ action: "add_to_collection", collection_id: id, ...(section && { section_id: section }) }, { done: (what) => `${what} added to ${quoted(to.name)}`, did: "added" });
    } catch (e) {
      setRefused(`Nothing was added. The collection was not created: ${(e as Error).message}`);
    }
  };
  return (
    <FormSheet title="Add to a collection" items={items} act="Add" doing="Adding…" state={{ busy: state.busy || create.isPending, failure: refused || state.failure }} dirty={to !== null} onClose={onClose} onSubmit={() => void add()}>
      <p className="text-muted-foreground">The {items.length === 1 ? "asset stays where it is" : "assets stay where they are"}. Everyone who can open the collection can also open its assets.</p>
      <PickOneField label="Collection" required missing="Choose a collection." source={COLLECTIONS} known={to ? [{ id: to.id, name: to.name }] : []} value={to?.id ?? null} onChange={(id, item) => { setTo(id && item ? { id, name: item.name } : null); setSection(""); }} />
      {to && !to.id.startsWith(NEW) && <SectionField collection={to.id} value={section} onChange={setSection} />}
    </FormSheet>
  );
}
