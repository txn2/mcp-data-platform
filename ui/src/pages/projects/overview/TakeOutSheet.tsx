import { toastWithUndo, undoChange } from "@/api/changes";
import type { ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { useItemsRefresh, useTakeOut, type ListedItem } from "@/api/portal/hooks/projectItems";
import { plural } from "@/lib/values";
import { AskSheet } from "../frame/AskSheet";
import { teamAccess } from "./things";

/** Asks before something leaves the project. It can be put back right after. */
export function TakeOutSheet({ project, item: i, onClose }: { project: ProjectHeader; item: ListedItem; onClose: () => void }) {
  const out = useTakeOut(project.id);
  const refresh = useItemsRefresh(project.id);
  const access = i.kind === "site" && teamAccess(i, project.id);
  const go = () => out.mutate({ kind: i.kind, item: i.id }, {
    onSuccess: ({ undo }) => {
      onClose();
      toastWithUndo("Removed from the project", undo && (() => undoChange(undo)), () => void refresh(), "Added back to the project");
    },
  });
  return (
    <AskSheet title={`Remove “${i.name.slice(0, 80)}” from the project?`} act="Remove" no="Cancel" busy={out.isPending && "Removing…"} failure={out.error && `The item could not be removed: ${out.error.message}`} onClose={onClose} onAct={go}>
      {i.kind === "webhook_source"
        ? <p>The webhook source and its files are no longer listed in the project. The source continues to work and its files remain in Resources.</p>
        : <p>The item itself is not deleted and its sharing settings are not changed.</p>}
      {access && <p><b>{plural(project.people, "person", "people")} on the team {project.people === 1 ? "loses" : "lose"} access to this site,</b> except people who have access in another way.</p>}
    </AskSheet>
  );
}
