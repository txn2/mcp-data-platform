import { useEnvironmentFacts, useOwnTables, useRemoveEnvironment } from "@/api/applications/environments";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { lastOf, sitesIn, type AppPage } from "../page/asks";
import { pageOf } from "../words";

interface Props extends AppPage {
  environment: string;
  onClose: () => void;
}

/** Takes an environment out. Its variables go with it, and its tables stay. */
export function RemoveEnvironment({ detail, id, environment, go, onClose }: Props) {
  const remove = useRemoveEnvironment(id);
  const sites = sitesIn(detail, environment);
  const schema = detail.application.environments.find((e) => e.name === environment)?.schema;
  const shared = detail.application.environments.some((e) => e.name !== environment && e.schema === schema);
  const close = (open: boolean) => !open && onClose();
  if (sites.length > 0) {
    const name = sites[0]!.part_id.split("/")[0];
    return (
      <ConfirmDialog
        open
        onOpenChange={close}
        title={`${environment} cannot be removed yet`}
        description={`The site “${name}”${sites.length > 1 ? ` and ${sites.length - 1} more use` : " uses"} it. Remove ${sites.length > 1 ? "these sites" : "that site"} from the application first.`}
        blocked
        other={{ label: "Open Parts", onPress: () => { onClose(); go(pageOf(id, "parts")); } }}
      />
    );
  }
  return (
    <ConfirmDialog
      open
      onOpenChange={close}
      title={`Remove the environment “${environment}”?`}
      description={
        <div className="grid gap-2">
          <p><b>Its variables are deleted permanently.</b> Its endpoints stop answering, and its automations stop running there.</p>
          {schema && <p>{shared ? "Its tables are kept because another environment uses them." : `The tables in the schema “${schema}” are kept until an administrator deletes them.`}</p>}
        </div>
      }
      confirmLabel="Remove environment"
      cancelLabel="Cancel"
      destructive
      onConfirm={async () => { await remove.mutateAsync(environment); onClose(); toast({ text: `${environment} was removed` }); }}
    />
  );
}

/** Ends that two environments use the same tables. */
export function OwnTables({ detail, id, environment, onClose }: Props) {
  const own = useOwnTables(id);
  const others = useEnvironmentFacts(id).data?.find((e) => e.name === environment)?.shares_with ?? [];
  const from = others[others.length - 1] ?? lastOf(detail).name;
  const version = detail.application.environments.find((e) => e.name === environment)?.version;
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Create separate tables for “${environment}”?`}
      description={
        <div className="grid gap-2">
          <p>The new tables have the same structure as those of {from} and are empty. Data in {from} is not changed.</p>
          <p><b>From then on, {environment} no longer sees the data of {from}.</b> You cannot undo this here.</p>
        </div>
      }
      confirmLabel="Create the tables"
      busyLabel="Creating…"
      onConfirm={async () => { await own.mutateAsync({ env: environment, version }); onClose(); toast({ text: `Separate tables were created for ${environment}` }); }}
    />
  );
}
