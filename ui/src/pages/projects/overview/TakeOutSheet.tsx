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
      toastWithUndo("Taken out of the project", undo && (() => undoChange(undo)), () => void refresh(), "It is back in the project");
    },
  });
  return (
    <AskSheet title={`Take “${i.name.slice(0, 80)}” out of the project?`} act="Take it out" no="Leave it" busy={out.isPending && "Taking it out…"} failure={out.error && `It was not taken out: ${out.error.message}`} onClose={onClose} onAct={go}>
      {i.kind === "webhook_source"
        ? <p>Its files are no longer listed here, and it leaves the Overview. The source goes on working, and its files stay in Resources.</p>
        : <p>The item itself is not deleted, and its own sharing does not change.</p>}
      {access && <p><b>{plural(project.people, "person", "people")} on the team {project.people === 1 ? "loses" : "lose"} access to this site,</b> except people who also have access of their own.</p>}
    </AskSheet>
  );
}
