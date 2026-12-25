import { useQueryClient } from "@tanstack/react-query";

import { bulk, type BulkResult, type UndoTicket } from "@/api/changes";
import { againCollections, takeBackCollections, type CollectionBulk, type CollectionRow } from "@/api/portal/hooks/collectionList";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { ShareDialog } from "@/components/ShareDialog";
import type { Nouns } from "@/lib/list";
import { nameInTitle } from "@/lib/question";
import { plural, sayCount } from "@/lib/values";
import { useChangeMany, type Partly } from "../list/partly";
import type { Navigate } from "../parts/AssetsFrame";
import { ChangeOwner } from "../parts/ChangeOwner";
import { ShareManySheet } from "../parts/ShareManySheet";

export const COLLECTIONS: Nouns = ["collection", "collections"];

export interface CollectionDoing {
  what: "project" | "share" | "owner" | "trash";
  items: CollectionRow[];
}

/** What the questions about a collection need to know of it. */
export type CollectionAsked = Pick<CollectionRow, "id" | "name" | "assets" | "mine" | "owner_email" | "shared">;

/** Only the owner shares and deletes. An administrator who looks at everybody's may too. */
export const mayGiveCollection = (c: CollectionAsked, admin = false) => admin || c.mine;

type Done<T extends CollectionAsked = CollectionRow> = (applied: string[], left: Partly<T> | null) => void;

interface Props {
  doing: CollectionDoing;
  admin?: boolean;
  /** How many of them are not on the page that is shown. */
  away?: number;
  onClose: () => void;
  onDone: Done;
  onNavigate: Navigate;
}

/** The window over a list of collections for what is being done with them. */
export function CollectionWindow({ doing: { what, items }, admin, away = 0, onClose, onDone, onNavigate }: Props) {
  if (what === "project") return <AddToProjectDialog kind="collection" items={items.map(({ id, name }) => ({ id, name }))} onClose={onClose} onNavigate={onNavigate} />;
  if (what === "share") return <Share {...{ items, admin, onClose, onDone }} />;
  if (what === "owner") return <ChangeOwner kind="collection" items={items} onClose={onClose} onDone={onDone} />;
  return <ToTrash {...{ items, admin, away, onClose, onDone }} />;
}

function useChangeCollections<T extends CollectionAsked>(items: T[], onDone: Done<T>) {
  const qc = useQueryClient();
  return useChangeMany<T, CollectionBulk>(items, {
    nouns: COLLECTIONS,
    after: () => againCollections(qc),
    onDone,
    send: async (ids, { action, ...args }) => {
      const done = await bulk("/collections/bulk", action, ids, args) as BulkResult & { undo?: UndoTicket };
      return { applied: done.applied, skipped: done.skipped, undo: takeBackCollections({ ...done, action }) };
    },
  });
}

interface WindowProps<T extends CollectionAsked = CollectionRow> {
  items: T[];
  admin?: boolean;
  onClose: () => void;
  onDone: Done<T>;
}

function Share({ items, admin, onClose, onDone }: WindowProps) {
  const [one] = items as [CollectionRow];
  const state = useChangeCollections(items, onDone);
  if (items.length === 1) return <ShareDialog open target={{ type: "collection", id: one.id, name: one.name, ownerEmail: one.owner_email }} onOpenChange={(open) => { if (!open) onClose(); }} />;
  return (
    <ShareManySheet
      nouns={COLLECTIONS}
      count={items.length}
      others={items.filter((c) => !mayGiveCollection(c, admin)).length}
      mayEdit="Also change the collection and edit every asset in it."
      also="People who can open a collection can also open every asset in it."
      state={state}
      onClose={onClose}
      onShare={(shares, whom) => state.run({ action: "share", shares }, { done: (what) => `${what} shared with ${whom}`, did: "shared" })}
    />
  );
}

const sharedWith = ({ shared }: CollectionAsked) => Boolean(shared && (shared.people || shared.personas || shared.signed_in));

/** What happens to the assets, the public page and the people who had access. */
function sayWhatStays(gone: CollectionAsked[]): string {
  const assets = gone.reduce((n, c) => n + c.assets, 0);
  const one = gone.length === 1;
  return [
    assets > 0 && (assets === 1 ? "The asset stays in Assets." : `The ${sayCount(assets)} assets stay in Assets.`),
    gone.some((c) => c.shared?.link) && (gone.filter((c) => c.shared?.link).length === 1 ? "The public page will stop working." : "The public pages will stop working."),
    gone.some(sharedWith) && `People who had access only through ${one ? "this collection" : "these collections"} lose access.`,
    `You can restore the ${one ? "collection" : "collections"} from Trash for 30 days.`,
  ].filter(Boolean).join(" ");
}

function whose(gone: CollectionAsked[]): string {
  const n = gone.filter((c) => !c.mine).length;
  if (n === 0) return "";
  if (gone.length === 1) return `This collection belongs to ${gone[0]!.owner_email || "nobody"}.`;
  return n === gone.length ? "These collections belong to other people." : `${plural(n, "of these collections belongs", "of these collections belong")} to other people.`;
}

/** What the question before Trash says, a line for each thing to know. */
function Lost({ items, gone, away, also }: { items: CollectionAsked[]; gone: CollectionAsked[]; away: number; also?: string }) {
  const stay = items.length - gone.length;
  return (
    <div className="grid gap-2">
      {away > 0 && <p><b>{sayCount(away)} of the {sayCount(items.length)} you selected {away === 1 ? "is" : "are"} not on this page.</b></p>}
      {stay > 0 && <p>{plural(stay, "collection belongs", "collections belong")} to other people and will not be moved.</p>}
      {whose(gone) && <p><b>{whose(gone)}</b></p>}
      <p>{sayWhatStays(gone)}</p>
      {also && <p>{also}</p>}
    </div>
  );
}

/** Asks before collections go to Trash. */
export function ToTrash<T extends CollectionAsked>({ items, admin, away = 0, also, onClose, onDone }: WindowProps<T> & { away?: number; /** What else is lost with it. */ also?: string }) {
  const state = useChangeCollections(items, onDone);
  const gone = items.filter((c) => mayGiveCollection(c, admin));
  const one = gone.length === 1 ? gone[0]! : null;
  if (gone.length === 0) return <ConfirmDialog open onOpenChange={onClose} blocked title={`You cannot delete ${items.length === 1 ? "this collection" : "these collections"}`} description="Only the owner can move a collection to Trash." />;
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={one ? `Move ${nameInTitle(one.name, "collection")} to Trash?` : `Move ${plural(gone.length, "collection")} to Trash?`}
      name={one?.name}
      description={<Lost items={items} gone={gone} away={away} also={also} />}
      confirmLabel="Move to Trash"
      cancelLabel={one ? "Keep it" : "Keep them"}
      loading={state.busy}
      error={state.failure || undefined}
      onConfirm={() => state.run({ action: "trash" }, { done: (what) => `${what} moved to Trash`, did: "moved" })}
    />
  );
}
