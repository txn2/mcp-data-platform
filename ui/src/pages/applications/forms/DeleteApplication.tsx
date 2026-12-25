import { useDeleteApplication } from "@/api/applications/one";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { lastOf, type AppPage } from "../page/asks";
import { PAGE } from "../words";

/** Deletes the application. What it is made of stays, and that is said first. */
export function DeleteApplication({ detail, go, onClose }: AppPage & { onClose: () => void }) {
  const { application } = detail;
  const remove = useDeleteApplication(application);
  const used = lastOf(detail).release > 0;
  const run = async () => {
    await remove.mutateAsync();
    go(PAGE, { replace: true });
    toast({ text: `${application.name} was deleted` });
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Delete “${application.name}”?`}
      name={application.name}
      typeName={used}
      description={
        <div className="grid gap-2">
          <p>{used && "Its web addresses stop answering at once. "}Its releases, environments, variables and secrets are deleted permanently.</p>
          <p>Its automations and sites are kept. The automations then run their newest version, also if it was never released. The data in its database is kept.</p>
        </div>
      }
      confirmLabel="Delete application"
      cancelLabel="Keep it"
      destructive
      onConfirm={run}
    />
  );
}
