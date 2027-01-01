import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Archive, ArchiveRestore, BookOpen, CalendarDays, ChevronDown, ClipboardList, Copy, ExternalLink, FolderPlus, Layers, Link, LogOut, MessagesSquare, Plus, SquareCheck, Upload, UserPlus } from "lucide-react";

import { PROJECTS, useArchiveProject, useLeaveProject, type ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { ActionMenu } from "@/components/ui/action-menu";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { copyLink, copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { NewProjectSheet } from "../list/NewProjectSheet";
import { useProjectLogs } from "../logs/LogButton";
import { LogSheet } from "../logs/LogSheet";
import { actions, takesSubProject, TOO_DEEP, toProject, type May, type Navigate } from "../words";
import { AskSheet } from "./AskSheet";
import { TextMenu } from "./TextMenu";
import { withNew } from "./useAsked";

interface MenuProps {
  project: ProjectHeader;
  may: May;
  onNavigate: Navigate;
}

/** What can be put into a project, from any of its parts. */
export function AddMenu({ project, may, main, onNavigate }: MenuProps & { /** The part has no main action of its own. */ main: boolean }) {
  const [sub, setSub] = useState(false);
  const [entry, setEntry] = useState(false);
  const { here, on } = useProjectLogs(project);
  const phone = useIsMobile();
  const { feedback } = usePortalAccess();
  const qc = useQueryClient();
  const go = (part: string, what: string) => () => onNavigate(withNew(toProject(project.id, part), what));
  return (
    <>
      <TextMenu
        variant={main ? "default" : "outline"}
        className=""
        text={<><Plus aria-hidden />Add<ChevronDown aria-hidden className="size-3.5" /></>}
        groups={[
          [
            { id: "item", label: "Work item…", icon: SquareCheck, onSelect: go("/work", "item") },
            { id: "epic", label: "Epic…", icon: Layers, onSelect: go("/work", "epic") },
            ...actions(feedback && { id: "topic", label: "Topic…", hint: "In Discussions", icon: MessagesSquare, onSelect: go("/discussions", "topic") }),
            { id: "date", label: "Date…", hint: "A launch, an audit or a holiday", icon: CalendarDays, onSelect: go("/timeline", "date") },
            { id: "page", label: "Knowledge page…", icon: BookOpen, onSelect: go("/knowledge", "page") },
            { id: "files", label: "Files to Resources…", icon: Upload, onSelect: go("/resources", "files") },
            { id: "thing", label: "Existing item…", hint: "A site, asset or table", icon: Link, onSelect: go("", "thing") },
          ],
          // On a wide screen it is a button of its own.
          actions(phone && here && { id: "entry", label: "Entry in a logbook…", icon: ClipboardList, onSelect: () => setEntry(true) }),
          actions(
            may.lead && { id: "person", label: "Person…", icon: UserPlus, onSelect: go("/team", "person") },
            { id: "sub", label: "Sub-project…", icon: FolderPlus, reason: takesSubProject(project) ? undefined : TOO_DEEP, onSelect: () => setSub(true) },
          ),
        ]}
      />
      {entry && <LogSheet start={{ on }} project={project.id} onClose={() => setEntry(false)} />}
      {sub && <NewProjectSheet inside={project} onClose={() => setSub(false)} onNavigate={onNavigate} onChanged={() => void qc.invalidateQueries({ queryKey: PROJECTS })} />}
    </>
  );
}

const ONLY_LEAD = "You are the only lead. Assign another lead first";

export function MoreMenu({ project, may, onNavigate }: MenuProps) {
  const [asking, setAsking] = useState<"archive" | "leave" | null>(null);
  const archive = useArchiveProject(project.id);
  const { id, key, you, status } = project;
  return (
    <>
      <ActionMenu
        label="More actions"
        groups={[
          [
            { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(window.location.href) },
            { id: "key", label: `Copy key ${key}`, icon: Copy, onSelect: () => copyText(key, "The key", `${key} copied`) },
            { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(inBase(toProject(id)), "_blank", "noopener") },
          ],
          actions(
            may.lead && status === "active" && { id: "archive", label: "Archive…", hint: "Hide it from active projects", icon: Archive, onSelect: () => setAsking("archive") },
            may.lead && status === "archived" && { id: "active", label: "Restore", icon: ArchiveRestore, onSelect: () => archive.mutate("active", { onError: (e) => toast({ text: `The project could not be restored: ${e.message}` }) }) },
          ),
          actions(you.named && { id: "leave", label: "Leave project…", icon: LogOut, reason: you.only_lead ? ONLY_LEAD : undefined, onSelect: () => setAsking("leave") }),
        ]}
      />
      {asking === "archive" && <ArchiveQuestion project={project} onClose={() => setAsking(null)} />}
      {asking === "leave" && <LeaveQuestion project={project} onClose={() => setAsking(null)} onNavigate={onNavigate} />}
    </>
  );
}

export function ArchiveQuestion({ project: { id, open }, onClose }: { project: ProjectHeader; onClose: () => void }) {
  const archive = useArchiveProject(id);
  return (
    <AskSheet title="Archive this project?" act="Archive project" busy={archive.isPending && "Archiving…"} failure={archive.error && `The project could not be archived: ${archive.error.message}`} onClose={onClose} onAct={() => archive.mutate("archived", { onSuccess: onClose })}>
      <p>The project is removed from the list of active projects. Its content and the team’s access are kept.</p>
      {open > 0 && <p>{plural(open, "work item")} {open === 1 ? "is" : "are"} still open.</p>}
      <p>A lead can restore it at any time.</p>
    </AskSheet>
  );
}

export function LeaveQuestion({ project: { id, name }, onClose, onNavigate }: { project: ProjectHeader; onClose: () => void; onNavigate: Navigate }) {
  const leave = useLeaveProject(id);
  const qc = useQueryClient();
  const me = useAuthStore((s) => s.user?.email ?? "");
  const go = () => leave.mutate(me, {
    onSuccess: () => {
      onNavigate("/projects");
      toast({ text: `You left “${name}”` });
      void qc.invalidateQueries({ queryKey: PROJECTS });
    },
  });
  return (
    <AskSheet title="Leave this project?" act="Leave project" no="Cancel" busy={leave.isPending && "Leaving…"} failure={leave.error && `You could not be removed from the team: ${leave.error.message}`} onClose={onClose} onAct={go}>
      <p>You will lose access to this project until a lead adds you again. Work items assigned to you are not changed.</p>
    </AskSheet>
  );
}
