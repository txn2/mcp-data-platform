import { toastWithUndo, undoChange } from "@/api/changes";
import { useDomainsRefresh, useRemoveDomain, type AnyDomain } from "@/api/sites/domains";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { toast } from "@/lib/toast";
import { RemoveWords } from "../domains/ChangeDomain";
import { wordsOf } from "../words";

export function RemoveAnyDomain({ domain: d, onClose, onRemoved }: { domain: AnyDomain; onClose: () => void; onRemoved: () => void }) {
  const remove = useRemoveDomain();
  const refresh = useDomainsRefresh(d.site);
  const act = () => remove.mutate(d.hostname, {
    onSuccess: ({ undo }) => {
      onRemoved();
      refresh();
      const said = `${d.hostname} removed`;
      if (undo) toastWithUndo(said, () => undoChange(undo), refresh);
      else toast({ text: said });
    },
  });
  return (
    <AskSheet title={`Remove ${d.hostname}?`} act="Remove domain" no="Cancel" danger busy={remove.isPending && "Removing…"} failure={remove.error && `The domain could not be removed. ${wordsOf(remove.error)}`} onClose={onClose} onAct={act}>
      <RemoveWords lead={d.redirects_here ?? []} application={d.opens === "application"} />
    </AskSheet>
  );
}
