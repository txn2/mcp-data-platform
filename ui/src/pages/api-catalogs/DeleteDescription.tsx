import { useDeleteDescription, useDescriptionUses, type ApiDescription, type OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Loaded } from "@/pages/connections/parts";
import { sayUsers } from "./users";
import { sayNames, uses } from "./words";

export function DeleteDescription({ catalog, description: d, onClose, onDeleted }: { catalog: OneCatalog; description: ApiDescription; onClose: () => void; onDeleted: () => void }) {
  const remove = useDeleteDescription(catalog.id);
  const used = useDescriptionUses(catalog.id, d.name);
  const users = catalog.connections;
  const run = async () => {
    await remove.mutateAsync(d.name).catch((e: Error) => { throw new Error(`The API description could not be deleted: ${e.message}`); });
    toast({ text: `${nameInTitle(d.title, "description")} was deleted` });
    onDeleted();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Delete ${nameInTitle(d.title, "description")}?`}
      name={d.title}
      description={
        <>
          <p>{users.length ? `${sayNames(users.map((c) => c.name))} ${users.length === 1 ? "loses" : "lose"} ${plural(d.operations, "operation")} immediately.` : "No connection uses this catalog."}</p>
          {users.length > 0 && (
            <div className="mt-2">
              <Loaded from={used} what="The list of items that use its operations">
                {({ data }) => <p>{data.length ? `${sayUsers(data, true)} ${uses(data.length)} some of them and will fail.` : "Its operations are not used in this portal."}</p>}
              </Loaded>
            </div>
          )}
          <p className="mt-2">This cannot be undone.</p>
        </>
      }
      confirmLabel="Delete"
      cancelLabel="Cancel"
      destructive
      onConfirm={run}
    />
  );
}
