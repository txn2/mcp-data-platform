import { useDeleteSource, useFindMissing, type SourcePage } from "@/api/admin/hooks/webhookList";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { formatBytes } from "@/lib/format";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Stops } from "../shared/TurnOff";
import { isOutbox } from "../words";

function Kind({ source: { kind, what } }: { source: SourcePage }) {
  if (kind === "http") return <p>Requests to its address are refused from then on.</p>;
  if (kind === "imap") return <p>The attachments that it saved are deleted too. The messages stay in the mailbox.</p>;
  if (kind === "form") return <><p><b>The form “{what}” can no longer be sent.</b> The files that people uploaded with their answers are deleted too.</p><p>To stop only the form, change the automation.</p></>;
  return <p>{isOutbox(what) ? "New rows stay in the table of the application." : "The portal no longer listens to the database."}</p>;
}

function Lost({ source: { events, bytes, table } }: { source: SourcePage }) {
  const name = <code className="text-code wrap-anywhere">{table}</code>;
  if (!events) return <p>It has no events. Its table {name} is deleted.</p>;
  return <p><b>About {plural(events, "event")} ({formatBytes(bytes)}) are deleted,</b> and the table {name}. Queries and reports that use this table stop working.</p>;
}

/** Asks before a source is deleted, and says how much is lost and what stops. */
export function DeleteSource({ source, onClose, onDeleted }: { source: SourcePage; onClose: () => void; onDeleted: () => void }) {
  const remove = useDeleteSource();
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={(open) => !open && onClose()}
      title={`Delete ${nameInTitle(source.name, "source")}?`}
      name={source.name}
      typeName={source.events > 0}
      confirmLabel="Delete"
      cancelLabel="Keep it"
      busyLabel="Deleting…"
      loading={remove.isPending}
      error={remove.error ? `It was not deleted: ${remove.error.message}` : undefined}
      description={<><Lost source={source} /><Kind source={source} /><Stops source={source} /><p>This cannot be undone.</p></>}
      onConfirm={() => remove.mutate(source.name, { onSuccess: onDeleted })}
    />
  );
}

/** The repair after a restore: adds what the table does not have. */
export function FindMissing({ name, onClose }: { name: string; onClose: () => void }) {
  const find = useFindMissing(name);
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title="Find missing events?"
      confirmLabel="Find them"
      cancelLabel="Cancel"
      busyLabel="Looking…"
      loading={find.isPending}
      error={find.error ? `It was not finished: ${find.error.message}` : undefined}
      description={<><p>Use this if events are missing from the table after a restore. The portal goes through all files of “{name}” and adds what the table does not have.</p><p>With many events this takes minutes, and the file storage is slower meanwhile.</p></>}
      onConfirm={() => find.mutate(undefined, { onSuccess: () => { onClose(); toast({ text: "Finished. The table has all events." }); } })}
    />
  );
}
