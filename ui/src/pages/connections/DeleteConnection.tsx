import { useDeleteConnection, type ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionUses, type ConnectionUses } from "@/api/admin/hooks/connectionPage";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { sayHidden, sayUse } from "./uses";

function WhatFails({ uses, failed }: { uses?: ConnectionUses; failed: boolean }) {
  if (failed) return <p>The items that use this connection could not be loaded. Deleting it can break them.</p>;
  if (!uses) return <p>Loading items that use this connection…</p>;
  if (uses.total === 0) return <p>No known uses. Automations that create the connection name while they run are not detected.</p>;
  return <p>{uses.total === 1 ? "The item that uses it" : "The items that use it"} will stop working. Automations that create the connection name while they run are not listed.</p>;
}

const affected = (uses: ConnectionUses) => [...uses.data.map((u) => `${u.name} (${sayUse(u)})`), sayHidden(uses)].filter(Boolean);

/** Asks before a connection is deleted, and names what stops working. */
export function DeleteConnection({ connection, onClose, onDeleted }: { connection: ListedConnection; onClose: () => void; onDeleted?: () => void }) {
  const uses = useConnectionUses(connection);
  const remove = useDeleteConnection();
  const { name, tools, kind, sign_in: signIn } = connection;
  const items = uses.data ? affected(uses.data) : [];
  const lost = [kind === "mcp" && tools > 0 && ` Assistants can no longer use its ${plural(tools, "tool")}.`, signIn && signIn.state !== "never" && " Its sign-in is also deleted."];
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={(open) => !open && onClose()}
      title={`Delete ${nameInTitle(name, "connection")}?`}
      name={name}
      confirmLabel="Delete"
      cancelLabel="Cancel"
      busyLabel="Deleting…"
      loading={remove.isPending}
      affected={items.length ? { label: "These items will stop working", items } : undefined}
      error={remove.error ? `The connection could not be deleted: ${remove.error.message}` : undefined}
      description={
        <>
          <p>The connection stops working immediately. This cannot be undone.{lost}</p>
          <WhatFails uses={uses.data} failed={uses.isError} />
        </>
      }
      onConfirm={() => remove.mutate(connection, {
        onSuccess: () => {
          toast({ text: `“${name}” was deleted` });
          onClose();
          onDeleted?.();
        },
      })}
    />
  );
}
