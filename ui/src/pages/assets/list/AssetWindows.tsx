import type { AssetRow } from "@/api/portal/hooks/assetList";
import { useItemUses } from "@/api/portal/hooks/whoCanOpen";
import { sayLoss } from "@/components/reading/loss";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { ShareDialog } from "@/components/ShareDialog";
import { nameInTitle } from "@/lib/question";
import { plural, sayCount } from "@/lib/values";
import type { Navigate } from "../parts/AssetsFrame";
import { ChangeOwner } from "../parts/ChangeOwner";
import { ShareManySheet } from "../parts/ShareManySheet";
import { AddTagsSheet, AddToCollectionSheet, OutdatedSheet, RemoveTagsSheet, SetStatusSheet, type FormProps } from "./AssetForms";
import { mayGive, useApply, type AssetDoing } from "./doing";
import type { Partly } from "./partly";

const FORMS = { tags: AddTagsSheet, untag: RemoveTagsSheet, collection: AddToCollectionSheet, status: SetStatusSheet, outdated: OutdatedSheet };

interface Props {
  doing: AssetDoing;
  /** The reader looks at everybody's assets. */
  admin?: boolean;
  /** How many of them are not on the page that is shown. */
  away?: number;
  onClose: () => void;
  onDone: (doing: AssetDoing, applied: string[], left: Partly<AssetRow> | null) => void;
  onNavigate: Navigate;
}

/** The window over a list of assets for what is being done with them. */
export function AssetWindow({ doing, admin, away = 0, onClose, onDone, onNavigate }: Props) {
  const { items, what } = doing;
  const form: FormProps = { items, onClose, onDone: (applied, left) => onDone(doing, applied, left) };
  switch (what) {
    case "project": return <AddToProjectDialog kind="asset" items={items.map(({ id, name }) => ({ id, name }))} onClose={onClose} onNavigate={onNavigate} />;
    case "share": return <Share {...form} admin={admin} />;
    case "owner": return <ChangeOwner kind="asset" {...form} />;
    case "trash": return <ToTrash {...form} admin={admin} away={away} />;
    default: {
      const Form = FORMS[what];
      return <Form {...form} />;
    }
  }
}

function Share({ items, admin, onClose, onDone }: FormProps & { admin?: boolean }) {
  const [one] = items as [AssetRow];
  const state = useApply(items, onDone);
  if (items.length === 1) return <ShareDialog open target={{ type: "asset", id: one.id, name: one.name, ownerEmail: one.owner_email }} onOpenChange={(open) => { if (!open) onClose(); }} />;
  return (
    <ShareManySheet
      nouns={["asset", "assets"]}
      count={items.length}
      others={items.filter((a) => !mayGive(a, admin)).length}
      mayEdit="Also edit the asset, its tags and its status."
      state={state}
      onClose={onClose}
      onShare={(shares, whom) => state.run({ action: "share", shares }, { done: (what) => `${what} shared with ${whom}`, did: "shared" })}
    />
  );
}

const isShared = ({ shared }: AssetRow) => Boolean(shared && (shared.people || shared.personas || shared.signed_in || shared.link));

/** "This asset belongs to Marcus Webb." An administrator can also delete what is not theirs. */
function whose(items: AssetRow[]): string {
  const n = items.filter((a) => !a.mine).length;
  if (n === 0) return "";
  if (items.length === 1) return `This asset belongs to ${items[0]!.owner_email || "nobody"}.`;
  return n === items.length ? "These assets belong to other people." : `${plural(n, "of these assets belongs", "of these assets belong")} to other people.`;
}

function whoLoses(items: AssetRow[]): string {
  const n = items.filter(isShared).length;
  if (n === 0) return "";
  if (items.length === 1) return "The people it is shared with will lose access. ";
  return `${plural(n, "is", "are")} shared. The people ${n === 1 ? "it is" : "they are"} shared with will lose access. `;
}

/** What the question before Trash says, a line for each thing to know. */
function Lost({ items, gone, away }: { items: AssetRow[]; gone: AssetRow[]; away: number }) {
  const stay = items.length - gone.length;
  const one = gone.length === 1;
  const theirs = whose(gone);
  const uses = useItemUses("assets", one ? gone[0]!.id : "");
  return (
    <div className="grid gap-2">
      {away > 0 && <p><b>{sayCount(away)} of the {sayCount(items.length)} you selected {away === 1 ? "is" : "are"} not on this page.</b></p>}
      {stay > 0 && <p>{plural(stay, "asset belongs", "assets belong")} to other people and will not be moved.</p>}
      {theirs && <p><b>{theirs}</b></p>}
      {one && uses.data && <p>{sayLoss(uses.data.used_by, "asset")}</p>}
      <p>{whoLoses(gone)}You can restore {one ? "it" : "them"} from Trash for 30 days.</p>
    </div>
  );
}

/** Asks before assets go to Trash. */
export function ToTrash({ items, admin, away = 0, onClose, onDone }: FormProps & { admin?: boolean; away?: number }) {
  const state = useApply(items, onDone);
  const gone = items.filter((a) => mayGive(a, admin));
  const one = gone.length === 1 ? gone[0]! : null;
  if (gone.length === 0) return <ConfirmDialog open onOpenChange={onClose} blocked title={items.length === 1 ? "You cannot delete this asset" : "You cannot delete these assets"} description="Only the owner can move an asset to Trash." />;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      destructive
      title={one ? `Move ${nameInTitle(one.name, "asset")} to Trash?` : `Move ${plural(gone.length, "asset")} to Trash?`}
      name={one?.name}
      description={<Lost items={items} gone={gone} away={away} />}
      confirmLabel="Move to Trash"
      cancelLabel={one ? "Keep it" : "Keep them"}
      loading={state.busy}
      error={state.failure || undefined}
      onConfirm={() => state.run({ action: "delete" }, { done: (what) => `${what} moved to Trash`, did: "moved" })}
    />
  );
}
