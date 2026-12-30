import { useState } from "react";

import { useLogged, useLogs } from "@/api/portal/hooks/logs";
import { deleteProject, useProjectChange } from "@/api/portal/hooks/projectDetails";
import { useArchiveProject, type ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { AskSheet } from "../frame/AskSheet";
import { ArchiveQuestion } from "../frame/ProjectMenus";
import { PartCard, SheetButtons } from "../parts";
import { LoggedAtEnd } from "./LoggedAtEnd";
import { shorten, type Navigate, type PartProps } from "../words";

/** Archives or deletes the project. */
export function EndCard({ project, onNavigate }: PartProps) {
  const [asked, setAsked] = useState<"archive" | "delete" | null>(null);
  const archive = useArchiveProject(project.id);
  const archived = project.status === "archived";
  const close = () => setAsked(null);
  return (
    <PartCard title="Archive or delete">
      <p className="text-muted-foreground">{archived ? "This project is archived. It is hidden from the list of active projects. Its content still works." : "Archiving hides the project from the list of active projects and keeps its content. Deleting cannot be undone."}</p>
      <div className="flex flex-wrap gap-2">
        {archived
          ? <Button type="button" variant="outline" busy={archive.isPending && "Saving…"} onClick={() => archive.mutate("active", { onError: (e) => toast({ text: `The project could not be changed: ${e.message}` }) })}>Reactivate</Button>
          : <Button type="button" variant="outline" onClick={() => setAsked("archive")}>Archive…</Button>}
        <Button type="button" variant="outline" onClick={() => setAsked("delete")}>Delete…</Button>
      </div>
      {asked === "archive" && <ArchiveQuestion project={project} onClose={close} />}
      {asked === "delete" && (project.sub_projects.length > 0 ? <NotYet project={project} onClose={close} /> : <DeleteSheet project={project} onClose={close} onNavigate={onNavigate} />)}
    </PartCard>
  );
}

function NotYet({ project: { sub_projects: subs }, onClose }: { project: ProjectHeader; onClose: () => void }) {
  const [one, more] = [subs.length === 1, subs.length - 3];
  return (
    <AskSheet title="This project cannot be deleted yet" no="Close" onClose={onClose}>
      <p className="wrap-anywhere">{plural(subs.length, "sub-project")} {one ? "is" : "are"} in this project: {subs.slice(0, 3).map((s) => `“${shorten(s.name)}”`).join(", ")}{more > 0 && ` and ${more} more`}. Move or delete {one ? "it" : "them"} first.</p>
      <p>You can archive the project instead. Archiving hides it and keeps its content.</p>
    </AskSheet>
  );
}

/** From here on the name is too long to type. */
const TYPED = 40;

function DeleteSheet({ project: { id, name, open }, onClose, onNavigate }: { project: ProjectHeader; onClose: () => void; onNavigate: Navigate }) {
  const [typed, setTyped] = useState("");
  const word = name.length > TYPED ? "delete" : name;
  const logged = useLogged("project", id, useLogs().length > 0);
  const right = typed.trim().toLowerCase() === word.trim().toLowerCase();
  const del = useProjectChange(() => deleteProject(id));
  const go = () => del.mutate(undefined, {
    onSuccess: () => {
      onNavigate("/projects");
      toast({ text: `“${shorten(name)}” deleted` });
    },
  });
  return (
    <Sheet
      open
      kind="small"
      title={`Delete “${shorten(name)}” permanently?`}
      busy={del.isPending}
      dirty={false}
      onClose={onClose}
      onSubmit={go}
      failure={del.error && <Note tone="error" title="The project could not be deleted">{del.error.message}</Note>}
      footer={<SheetButtons busy={del.isPending} doing="Deleting…" danger disabled={!right || logged.isLoading} onClose={onClose}>Delete project</SheetButtons>}
    >
      <ul className="grid list-disc gap-1 pl-4.5">
        <li><b>Deleted:</b> epics and work items{open > 0 && `, ${sayCount(open)} of them still open`}, knowledge pages of this project, the team, the attributes and the timeline.</li>
        <li><b>Access removed:</b> the team loses access to sites shared through this project.</li>
        <li><b>Kept:</b> linked items, and the project’s files in Resources. Only administrators can move those files afterwards.</li>
      </ul>
      <LoggedAtEnd project={id} read={logged} />
      <p>This cannot be undone.</p>
      <TextField label={`Type “${word}” to confirm`} required value={typed} onChange={setTyped} />
    </Sheet>
  );
}
