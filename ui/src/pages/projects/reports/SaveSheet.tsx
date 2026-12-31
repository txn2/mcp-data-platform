import { useState } from "react";

import { useProjects } from "@/api/portal/hooks/projects";
import { useChangeReport, useSaveReport, type SavedReport } from "@/api/portal/hooks/savedReports";
import { Button } from "@/components/ui/button";
import { ListField, RadioField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { useAuthStore } from "@/stores/auth";
import type { ReportLook } from "./reportAddress";

/** What the sheet is open for. */
export type Asking = { does: "save" } | { does: "copy" | "edit"; of: SavedReport };

/** A listbox has no empty value, so nobody else is "me". */
type Who = Exclude<SavedReport["shared"], ""> | "me";

const TITLES = { save: "Save report", copy: "Save a copy of the report", edit: "Name and sharing" };

interface Props {
  asking: Asking;
  look: ReportLook;
  /** On the page of a project. */
  project?: string;
  onClose: () => void;
  onSaved: (r: SavedReport) => void;
}

/** What the sheet starts with: the report as it is, a copy that is the reader's own, or nothing. */
function startOf(asking: Asking, here = ""): { name: string; shared: Who; team: string } {
  if (asking.does === "save") return { name: "", shared: "me", team: here };
  const { name, shared, shared_with } = asking.of;
  const team = shared_with?.id ?? here;
  return asking.does === "edit" ? { name, shared: shared || "me", team } : { name: `${name}, copy`, shared: "me", team };
}

/** Saves what was asked: a new report with these choices, or another name and other readers for one there is. */
function useSaved({ asking, look, onClose, onSaved }: Props) {
  const save = useSaveReport();
  const change = useChangeReport();
  const editing = asking.does === "edit";
  const send = (name: string, shared: Who, team: string) => {
    const input = { name: name.trim(), shared: shared === "me" ? ("" as const) : shared, project: shared === "project" ? team : undefined };
    const onSuccess = (r: SavedReport) => { toast({ text: `Report “${r.name}” saved` }); onClose(); if (!editing) onSaved(r); };
    if (asking.does === "edit") change.mutate({ id: asking.of.id, ...input }, { onSuccess });
    else save.mutate({ ...input, look }, { onSuccess });
  };
  const { isPending, error } = editing ? change : save;
  return { send, busy: isPending, failure: error?.message };
}

export function SaveSheet(props: Props) {
  const { asking, look, project, onClose } = props;
  const [start] = useState(() => startOf(asking, project ?? look.project));
  const [name, setName] = useState(start.name);
  const [shared, setShared] = useState(start.shared);
  const [team, setTeam] = useState(start.team);
  const { send, busy, failure } = useSaved(props);
  return (
    <Sheet
      open onClose={onClose} title={TITLES[asking.does]} dirty={name !== start.name || shared !== start.shared || team !== start.team} busy={busy} onSubmit={() => send(name, shared, team)} failure={failure}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>Save</Button></>}
    >
      <TextField label="Name" required value={name} max={100} onChange={setName} />
      <WhoOpensIt value={shared} team={team} onChange={setShared} onTeam={setTeam} />
      {shared !== "me" && <p className="text-muted-foreground">They open the same choices. The figures each person sees are those of the projects they have access to.</p>}
    </Sheet>
  );
}

const WITHHELD = "Your persona cannot share items.";

/** Sharing with a team takes a role that adds to the project, and sharing at all a persona that lets its people share. */
function WhoOpensIt({ value, team, onChange, onTeam }: { value: Who; team: string; onChange: (who: Who) => void; onTeam: (id: string) => void }) {
  const projects = (useProjects().data?.projects ?? []).filter((p) => p.role !== "viewer").map((p) => ({ value: p.id, label: p.name }));
  const reason = useAuthStore((s) => s.canShare()) ? undefined : WITHHELD;
  return (
    <RadioField<Who>
      label="Who can open it" required value={value} onChange={onChange}
      options={[{ value: "me", label: "Only you" }, { value: "project", label: "The team of a project", reason }, { value: "everyone", label: "Everyone", reason }]}
      under={{ project: <ListField label="Project" required value={projects.some((p) => p.value === team) ? team : null} options={projects} onChange={onTeam} /> }}
    />
  );
}
