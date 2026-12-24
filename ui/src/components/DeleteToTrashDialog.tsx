import { useTrash } from "@/api/portal/hooks/library";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";

// The one question asked before an asset or a collection is deleted (#3549),
// on every page that deletes one. Both go to Trash, so the question says where
// the item goes, for how long it can be restored, and what stops until it is.

type Deleted = "asset" | "collection";

const AFTER: Record<Deleted, string> = {
  asset: "Links and shares to it stop working until it is restored.",
  collection: "The assets in it are not deleted.",
};

/** TrashNote reads how long this deployment keeps a deleted item. It is drawn
 * only while the question is open; a number not known is left out. */
function TrashNote({ kind }: { kind: Deleted }) {
  const days = useTrash(false).data?.retention_days;
  const howLong = days ? ` for ${days} ${days === 1 ? "day" : "days"}` : "";
  return (
    <>
      It moves to Trash, where you can restore it{howLong}. {AFTER[kind]}
    </>
  );
}

export function DeleteToTrashDialog({
  kind,
  name,
  open,
  onOpenChange,
  deleting,
  error,
  onConfirm,
}: {
  kind: Deleted;
  name: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  deleting: boolean;
  /** Why the last try failed, shown in the question while it is open. */
  error?: Error | null;
  onConfirm: () => void | Promise<void>;
}) {
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Delete ${nameInTitle(name, kind)}?`}
      name={name}
      description={<TrashNote kind={kind} />}
      confirmLabel={`Delete ${kind}`}
      destructive
      loading={deleting}
      error={error && `The ${kind} was not deleted. ${error.message}`}
      onConfirm={onConfirm}
    />
  );
}
