import { useEffect, useState } from "react";
import { FolderOpen, LockKeyhole, Trash2 } from "lucide-react";

import { changedSince } from "@/api/changes";
import { useAllPlaced, useCollectionPage, useSaveCollection, type CollectionPageAnswer, type PlacedAsset } from "@/api/portal/hooks/collectionList";
import { useName } from "@/api/portal/hooks/names";
import { AskForAccess } from "@/components/access/AskForAccess";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { DetailPage } from "@/components/ui/detail";
import { Note, Say } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { useLatest } from "@/lib/useLatest";
import { sayWhen } from "@/lib/values";
import { NoAccess } from "@/pages/gate/ItemNoAccess";
import { QuickLook } from "../../list/QuickLook";
import type { Navigate } from "../../parts/AssetsFrame";
import { reachesOthers, sayReach } from "../../parts/who";
import { ToTrash } from "../CollectionWindows";
import { draftOf, isChanged, MOST, toSave, tooLong, type Draft } from "./draft";
import { EditorSections } from "./EditorSections";
import { SizeChoice } from "./SizeChoice";
import { TextPart } from "./TextPart";

interface Props {
  id: string;
  /** The list it belongs to: everybody's, for an administrator, or the reader's own. */
  path?: string;
  onNavigate: Navigate;
}

/** Where a collection is named, explained and put in order (#3362). */
export function CollectionEditor({ id, path = "/collections", onNavigate }: Props) {
  const page = useCollectionPage(id);
  const placed = useAllPlaced(page.data?.can_edit ? id : "");
  const [round, setRound] = useState(0);
  const here = `${path}/${encodeURIComponent(id)}`;
  const crumbs = crumbsOf(page.data, () => onNavigate(path), () => onNavigate(here));
  if (isClosed(page.error)) return <NoAccess type="collection" id={id} onNavigate={onNavigate} />;
  if (page.data && !page.data.can_edit) return <ViewOnly page={page.data} crumbs={crumbs} onOpen={() => onNavigate(here)} />;
  if (page.data && placed.data) {
    const again = async () => { await Promise.all([page.refetch(), placed.refetch()]); setRound(round + 1); };
    return <Editing key={`${id} ${round}`} page={page.data} placed={placed.data} {...{ crumbs, path, onNavigate }} onAgain={again} />;
  }
  const failed = [page, placed].find((read) => read.isError);
  return <DetailPage crumbs={crumbs} name="Edit collection" word="collection" load={failed ? "failed" : "loading"} onAgain={() => void failed?.refetch()} />;
}

const isClosed = (e: unknown) => [403, 404].includes((e as { status?: number } | null)?.status ?? 0);

type Crumbs = { label: string; onOpen: () => void }[];

const crumbsOf = (page: CollectionPageAnswer | undefined, toList: () => void, toPage: () => void): Crumbs => [{ label: "Collections", onOpen: toList }, { label: page?.name ?? "Collection", onOpen: toPage }];

/** For somebody who can open it and not change it. */
function ViewOnly({ page, crumbs, onOpen }: { page: CollectionPageAnswer; crumbs: Crumbs; onOpen: () => void }) {
  return (
    <DetailPage crumbs={crumbs} name="Edit collection" word="collection">
      <div className="rounded-lg border bg-card px-5 pb-5">
        <Say icon={LockKeyhole} title="You can view this collection, but not edit it" actions={<Button type="button" variant="outline" onClick={onOpen}>Open the collection</Button>}>
          Ask to be made an editor.
        </Say>
        <AskForAccess target={{ type: "collection", id: page.id }} />
      </div>
    </DetailPage>
  );
}

/** The draft, what was last saved of it, and saving it. */
function useDraft(page: CollectionPageAnswer, placed: PlacedAsset[]) {
  const [base, setBase] = useState(() => draftOf(page, placed));
  const [since, setSince] = useState(page.updated_at);
  const [draft, setDraft] = useState(base);
  const save = useSaveCollection(page.id);
  const changed = isChanged(draft, base);
  const long = tooLong(draft);
  const nameless = !draft.name.trim();
  const send = () => {
    if (save.isPending || !changed || long || nameless) return;
    const [sent, over] = [draft, changedSince(save.error)];
    save.mutate({ ...toSave(sent), since: over ? undefined : since }, { onSuccess: (now) => { setBase(sent); setSince(now.updated_at); } });
  };
  const discard = () => {
    setDraft(base);
    save.reset();
    toast({ text: "Changes discarded", undo: () => setDraft(draft) });
  };
  return { draft, setDraft, base, save, changed, long, nameless, send, discard, saved: save.isSuccess && !changed };
}

type Drafting = ReturnType<typeof useDraft>;

/** Saves with the keys of every editor, wherever the cursor is. */
function useSaveKeys(save: () => void) {
  const latest = useLatest(save);
  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      if (e.key !== "s" || !(e.metaKey || e.ctrlKey) || e.defaultPrevented) return;
      e.preventDefault();
      latest.current();
    };
    document.addEventListener("keydown", press);
    return () => document.removeEventListener("keydown", press);
  }, [latest]);
}

function Editing({ page, placed, crumbs, path, onNavigate, onAgain }: { page: CollectionPageAnswer; placed: PlacedAsset[]; crumbs: Crumbs; path: string; onNavigate: Navigate; onAgain: () => Promise<void> }) {
  const editing = useDraft(page, placed);
  const { draft, setDraft, base, changed, send } = editing;
  const [look, setLook] = useState<string | null>(null);
  const [trashing, setTrashing] = useState(false);
  const release = useUnsavedChangesGuard(changed);
  useSaveKeys(send);
  const reach = reachesOthers(page.who) ? sayReach(page.who, page.mine) : "";
  const set = (part: Partial<Draft>) => setDraft((d) => ({ ...d, ...part }));
  const looked = draft.items.filter((x) => x.asset);
  const at = looked.findIndex((x) => x.id === look);
  return (
    <DetailPage
      crumbs={[crumbs[0]!, { ...crumbs[1]!, label: base.name }]}
      name="Edit collection"
      word="collection"
      line={<p>{reach ? `${reach} can open this collection. They see your changes after you save.` : page.mine ? "Only you can open this collection." : "Only the owner can open this collection."}</p>}
      actions={page.can_manage && <ActionMenu label="More for this collection" destructive={[{ id: "trash", label: "Move to Trash…", icon: Trash2, onSelect: () => setTrashing(true) }]} />}
    >
      <div className="grid max-w-3xl grid-cols-[minmax(0,1fr)] gap-4 [&_[data-focus]]:scroll-mb-40">
        <TextField label="Name" required max={MOST.name} missing="Type a name." value={draft.name} onChange={(name) => set({ name })} />
        <TextPart label="Introduction" noun="introduction" value={draft.description} max={MOST.introduction} onChange={(description) => set({ description })} onSave={send} />
        <SizeChoice value={draft.size} onChange={(size) => set({ size })} />
        {draft.sections.length === 0 && <div className="rounded-lg border bg-card px-5"><Say icon={FolderOpen} title="No sections yet">A section holds assets in the order you choose.</Say></div>}
        <EditorSections draft={draft} onDraft={setDraft} reach={reach} onLook={setLook} onSave={send} />
        <SaveBar editing={editing} onAgain={onAgain} />
      </div>
      {at >= 0 && (
        <QuickLook
          id={looked[at]!.asset_id}
          row={looked[at]!.asset}
          settled
          steps={{ at, total: looked.length, onStep: (by) => setLook(looked[at + by]?.id ?? look) }}
          onClose={() => setLook(null)}
          onOpen={() => onNavigate(`${path}/${encodeURIComponent(page.id)}/assets/${encodeURIComponent(looked[at]!.asset_id)}`)}
          onAgain={() => setLook(null)}
        />
      )}
      {trashing && (
        <ToTrash
          items={[{ id: page.id, name: base.name, assets: base.items.length, mine: page.mine, owner_email: page.owner_email, shared: { people: page.who.people.length - 1, personas: page.who.personas.length, signed_in: page.who.everyone, link: page.who.link } }]}
          admin={page.can_manage}
          also={changed ? "Your changes on this page are not saved and will be lost." : undefined}
          onClose={() => setTrashing(false)}
          onDone={() => { release(); onNavigate(path); }}
        />
      )}
    </DetailPage>
  );
}

/** What became of the last save, where it is not simply done. */
function Trouble({ editing: { save }, onAgain }: { editing: Drafting; onAgain: () => Promise<void> }) {
  const clash = changedSince(save.error);
  const by = useName(clash?.by) || clash?.by || "Somebody";
  if (!save.error || save.isPending) return null;
  if (!clash) return <Note tone="error" title="The changes were not saved.">{save.error.message} They are still on this page.</Note>;
  return (
    <Note tone="warn" title={`${by} saved this collection ${clash.at ? sayWhen(new Date(clash.at)) : "in the meantime"}.`}>
      Your changes are still on this page. “Save my version” replaces that version.
      <div><Button type="button" variant="link" className="px-0" onClick={() => void onAgain()}>Drop my changes and show the version of {by}</Button></div>
    </Note>
  );
}

function sayState({ long, changed, saved, nameless }: Drafting): string {
  if (nameless) return "Type a name to save.";
  if (long) return `${long} is too long. Shorten the text to save.`;
  if (changed) return "Not saved yet";
  return saved ? "Saved" : "No changes";
}

function SaveBar({ editing, onAgain }: { editing: Drafting; onAgain: () => Promise<void> }) {
  const { save, changed, long, nameless, send, discard } = editing;
  const still = !changed && "There is nothing to save.";
  return (
    <div data-slot="save-bar" className="sticky -bottom-3 z-10 -mx-1 grid gap-2 border-t bg-background px-1 py-3 sm:-bottom-6">
      <Trouble editing={editing} onAgain={onAgain} />
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" busy={save.isPending && "Saving…"} reason={still || (nameless && "Type a name first.") || (long && "A text is too long.")} onClick={send}>{changedSince(save.error) ? "Save my version" : "Save"}</Button>
        <Button type="button" variant="outline" disabled={save.isPending} reason={still} onClick={changedSince(save.error) ? () => void onAgain() : discard}>Discard changes</Button>
        <span role="status" className="text-muted-foreground">{sayState(editing)}</span>
      </div>
    </div>
  );
}
