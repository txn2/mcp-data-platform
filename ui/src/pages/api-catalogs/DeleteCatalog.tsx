import { useDeleteCatalog, type Catalog } from "@/api/admin/hooks/apiCatalogs";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { fullName, sayNames, uses } from "./words";

/** A catalog that connections use says which, and offers the way out of it. */
export function DeleteCatalog({ catalog, onClose, onDeleted, first }: {
  catalog: Catalog;
  onClose: () => void;
  onDeleted: () => void;
  /** What to do first while connections use it, as a sentence for one and for several, and the button that leads there. */
  first: { say: [string, string]; label: string; onPress: () => void };
}) {
  const remove = useDeleteCatalog();
  const name = fullName(catalog);
  const users = catalog.connections;
  const run = async () => {
    await remove.mutateAsync(catalog.id).catch((e: Error) => { throw new Error(`The catalog could not be deleted: ${e.message}`); });
    toast({ text: `${nameInTitle(name, "catalog")} was deleted` });
    onDeleted();
  };
  if (users.length > 0) {
    return (
      <ConfirmDialog
        open
        blocked
        onOpenChange={onClose}
        title={`${nameInTitle(name, "catalog")} is in use`}
        name={name}
        description={<p>{sayNames(users.map((c) => c.name))} {uses(users.length)} it. {first.say[users.length === 1 ? 0 : 1]}, then delete the catalog.</p>}
        other={first}
      />
    );
  }
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Delete ${nameInTitle(name, "catalog")}?`}
      name={name}
      description={<p>The catalog is deleted{catalog.descriptions > 0 && `, with ${plural(catalog.descriptions, "API description")} and its knowledge`}. It is not used by any connection. This cannot be undone.</p>}
      confirmLabel="Delete"
      cancelLabel="Cancel"
      destructive
      onConfirm={run}
    />
  );
}
