import { useDeleteConnection, type ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionUses, type ConnectionUses } from "@/api/admin/hooks/connectionPage";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { sayHidden, sayUse } from "./uses";

function WhatFails({ uses, failed }: { uses?: ConnectionUses; failed: boolean }) {
  if (failed) return <p>What uses it could not be loaded, so something may fail.</p>;
  if (!uses) return <p>Looking for what uses it…</p>;
  if (uses.total === 0) return <p>Nothing that the portal knows uses it. An automation that puts the name together while it runs is not found.</p>;
  return <p>{uses.total === 1 ? "What uses it" : "Everything that uses it"} will fail. An automation that puts the name together while it runs is not listed.</p>;
}

const affected = (uses: ConnectionUses) => [...uses.data.map((u) => `${u.name} (${sayUse(u)})`), sayHidden(uses)].filter(Boolean);

/** Asks before a connection is deleted, and names what stops working. */
export function DeleteConnection({ connection, onClose, onDeleted }: { connection: ListedConnection; onClose: () => void; onDeleted?: () => void }) {
  const uses = useConnectionUses(connection);
  const remove = useDeleteConnection();
  const { name, tools, kind, sign_in: signIn } = connection;
  const items = uses.data ? affected(uses.data) : [];
  const lost = [kind === "mcp" && tools > 0 && ` Assistants lose its ${plural(tools, "tool")}.`, signIn && signIn.state !== "never" && " Its sign-in is deleted too."];
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={(open) => !open && onClose()}
      title={`Delete ${nameInTitle(name, "connection")}?`}
      name={name}
      confirmLabel="Delete"
      cancelLabel="Keep it"
      busyLabel="Deleting…"
      loading={remove.isPending}
      affected={items.length ? { label: "These will fail", items } : undefined}
      error={remove.error ? `It was not deleted: ${remove.error.message}` : undefined}
      description={
        <>
          <p>The connection stops working at once. This cannot be undone.{lost}</p>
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
