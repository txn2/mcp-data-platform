import { useState } from "react";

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
import { shorten, type Navigate, type PartProps } from "../words";

/** Archives or deletes the project. */
export function EndCard({ project, onNavigate }: PartProps) {
  const [asked, setAsked] = useState<"archive" | "delete" | null>(null);
  const archive = useArchiveProject(project.id);
  const archived = project.status === "archived";
  const close = () => setAsked(null);
  return (
    <PartCard title="When it is over">
      <p className="text-muted-foreground">{archived ? "It is archived: not in the list of active projects, and everything in it still works." : "Archiving keeps everything and takes it off the list of active projects. Deleting cannot be undone."}</p>
      <div className="flex flex-wrap gap-2">
        {archived
          ? <Button type="button" variant="outline" busy={archive.isPending && "Saving…"} onClick={() => archive.mutate("active", { onError: (e) => toast({ text: `It was not changed: ${e.message}` }) })}>Make it active again</Button>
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
    <AskSheet title="It cannot be deleted yet" no="Close" onClose={onClose}>
      <p className="wrap-anywhere">{plural(subs.length, "sub-project")} {one ? "is" : "are"} inside: {subs.slice(0, 3).map((s) => `“${shorten(s.name)}”`).join(", ")}{more > 0 && ` and ${more} more`}. Move or delete {one ? "it" : "them"} first.</p>
      <p>If the work is over, archiving is enough. It takes the project off the list and keeps everything.</p>
    </AskSheet>
  );
}

/** From here on the name is too long to type. */
const TYPED = 40;

function DeleteSheet({ project: { id, name, open }, onClose, onNavigate }: { project: ProjectHeader; onClose: () => void; onNavigate: Navigate }) {
  const [typed, setTyped] = useState("");
  const word = name.length > TYPED ? "delete" : name;
  const right = typed.trim().toLowerCase() === word.trim().toLowerCase();
  const del = useProjectChange(() => deleteProject(id));
  const go = () => del.mutate(undefined, {
    onSuccess: () => {
      onNavigate("/projects");
      toast({ text: `“${shorten(name)}” is deleted` });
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
      failure={del.error && <Note tone="error" title="It was not deleted">{del.error.message}</Note>}
      footer={<SheetButtons busy={del.isPending} doing="Deleting…" danger disabled={!right} onClose={onClose}>Delete it</SheetButtons>}
    >
      <ul className="grid list-disc gap-1 pl-4.5">
        <li><b>Gone:</b> its epics and work items{open > 0 && `, ${sayCount(open)} of them still open`}, its own knowledge pages, its team, its attributes and its timeline.</li>
        <li><b>Its team loses</b> the sites that are shared with it.</li>
        <li><b>Stays:</b> what is only linked to it. Its files in Resources stay too, but only administrators can move them then.</li>
      </ul>
      <p>This cannot be undone. Archiving keeps everything.</p>
      <TextField label={`To go on, type “${word}”`} required value={typed} onChange={setTyped} />
    </Sheet>
  );
}
