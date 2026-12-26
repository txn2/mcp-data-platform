import { useState } from "react";
import { Check, Info, UserPlus } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { changeProject, useMovePreview, useProjectChange, type MovedLine, type MovePreview } from "@/api/portal/hooks/projectDetails";
import type { ProjectHeader, ProjectRow } from "@/api/portal/hooks/projectHeader";
import { useSharePersonas } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { LinkTo, PartCard, SheetButtons } from "../parts";
import { useProjectSource } from "../projectSource";
import { names } from "../team/teamWords";
import { DEEPEST, shorten, toProject, type Navigate, type PartProps } from "../words";

/** The project this one is part of, and moving it. */
export function PlaceCard({ project, may, onNavigate }: PartProps) {
  const [moving, setMoving] = useState(false);
  const parent = project.path?.[project.path.length - 1];
  return (
    <PartCard title="Parent project" side={may.lead && <Button type="button" variant="outline" onClick={() => setMoving(true)}>Move…</Button>}>
      {project.parent_hidden && !parent
        ? <p>A project you do not have access to.</p>
        : parent
          ? <><p><LinkTo to={toProject(parent.id)} onNavigate={onNavigate} className="wrap-anywhere text-link">{parent.name}</LinkTo></p><p className="text-muted-foreground">Its team can also open this project.</p></>
          : <p className="text-muted-foreground">This project has no parent project.</p>}
      {moving && <MoveSheet project={project} parent={parent} onNavigate={onNavigate} onClose={() => setMoving(false)} />}
    </PartCard>
  );
}


/** Why this project cannot go under another one. */
function whyNot(project: ProjectHeader, parent?: string) {
  return (p: ProjectRow) => {
    if (p.id === project.id) return "This project";
    if (p.path?.some((a) => a.id === project.id)) return "Sub-project of this project";
    if (p.id === parent) return "Current place";
    if (p.depth + project.height > DEEPEST) return project.height > 1 ? "Exceeds the limit of three levels" : "Projects go three levels deep";
    return p.role === "viewer" ? "You have view-only access" : undefined;
  };
}

interface Place {
  how: "under" | "own";
  to: PickItem | null;
}
/** The project it goes under, "" for none, null while nothing is chosen. */
const targetOf = ({ how, to }: Place) => (how === "own" ? "" : (to?.id ?? null));
const aboveOf = (p: ProjectHeader) => p.path?.[p.path.length - 1]?.id ?? "";
const standsAlone = (p: ProjectHeader) => !p.path?.length && !p.parent_hidden;
const losesIt = (preview?: MovePreview) => Boolean(preview?.you?.now.role && !preview.you.then.role);

const Above = ({ source, to, error, onChange }: { source: PickSource; to: PickItem | null; error: Error | null; onChange: (to: PickItem | null) => void }) => <PickOneField label="Project" required missing="Select a project." source={source} known={to ? [to] : []} value={to?.id ?? null} onChange={(_, item) => onChange(item)} error={error?.message} />;

function sayMoved(loses: boolean, to: PickItem | null): string {
  if (loses) return "Project moved. You no longer have access to it";
  return to ? `Moved to “${shorten(to.name)}”` : "Moved to the top level";
}

function sayWhyNot(error: Error | null, loses: boolean, above?: string) {
  if (error) return <Note tone="error" title="The project could not be moved">{error.message}</Note>;
  return loses && <YouLoseIt above={above} />;
}

const YouLoseIt = ({ above }: { above?: string }) => <Note tone="warn" title="You will lose access to this project">You have access only through {above ? `“${shorten(above)}”` : "the project above"}. To keep access, add yourself on the Team page first.</Note>;

function MoveSheet({ project, parent, onNavigate, onClose }: { project: ProjectHeader; parent?: { id: string; name: string }; onNavigate: Navigate; onClose: () => void }) {
  const [{ how, to }, setPlace] = useState<Place>({ how: "under", to: null });
  const [sure, setSure] = useState(false);
  const put = (place: Partial<Place>) => { setPlace({ how, to, ...place }); setSure(false); };
  const target = targetOf({ how, to });
  const preview = useMovePreview(project.id, target);
  const source = useProjectSource(whyNot(project, parent?.id));
  const move = useProjectChange((id: string) => changeProject(project.id, { parent: id }));
  const loses = losesIt(preview.data);
  const warned = sure && loses;
  const send = () => {
    if (target === null) return;
    if (loses && !sure) return setSure(true);
    move.mutate(target, {
      onSuccess: () => {
        onClose();
        if (loses) onNavigate("/projects");
        const undo = loses || project.parent_hidden ? undefined : () => changeProject(project.id, { parent: aboveOf(project) });
        toastWithUndo(sayMoved(loses, target === "" ? null : to), undo, () => void move.refresh());
      },
    });
  };
  return (
    <Sheet
      open
      kind="small"
      title={`Move “${shorten(project.name)}”`}
      dirty={to !== null || how === "own"}
      busy={move.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={sayWhyNot(move.error, warned, parent?.name)}
      footer={<SheetButtons busy={move.isPending} doing="Moving…" onClose={onClose}>{warned ? "Move anyway" : "Move project"}</SheetButtons>}
    >
      <RadioField
        label="Location"
        required
        value={how}
        onChange={(v) => put({ how: v })}
        options={[{ value: "under", label: "Sub-project of another project" }, { value: "own", label: "Top level", reason: standsAlone(project) ? "Moved to the top level" : undefined }]}
        under={{ under: <Above source={source} to={to} error={target ? preview.error : null} onChange={(item) => put({ to: item })} /> }}
      />
      {target === null ? <p className="text-muted-foreground">The team of the parent project always has access. Moving the project changes who can open it.</p> : <MoveEffect preview={preview.data} failed={preview.isError} project={project} />}
    </Sheet>
  );
}

function useMovedNames() {
  const personas = useSharePersonas().data?.personas ?? [];
  const nameOf = (l: MovedLine) => (l.persona ? `everyone in ${personas.find((p) => p.name === l.persona)?.display_name || l.persona}` : l.name || l.email || "");
  return (lines: MovedLine[]) => names(lines.map(nameOf));
}

function GetIn({ lines, adds, namesOf }: { lines: MovedLine[]; adds: number; namesOf: (lines: MovedLine[]) => string }) {
  const [first] = lines;
  if (!first) return null;
  return <Line icon={UserPlus}><b>Will get access:</b> {namesOf(lines)}{first.project && `, from “${shorten(first.project)}”`}.{adds > lines.length && ` ${plural(adds, "person", "people")} in total.`}</Line>;
}

function MoveEffect({ preview, failed, project }: { preview?: MovePreview; failed: boolean; project: ProjectHeader }) {
  const namesOf = useMovedNames();
  if (failed) return null;
  if (!preview) return <p role="status" className="text-muted-foreground">Checking access…</p>;
  const drops = preview.out ?? [];
  const subs = project.sub_projects.length;
  return (
    <div role="status"><ul className="grid gap-1.5">
      <GetIn lines={preview.in ?? []} adds={preview.adds} namesOf={namesOf} />
      {drops.length > 0 && <Line icon={Info}><b>Will lose access:</b> {namesOf(drops)}, unless they are on this project’s own team.</Line>}
      {preview.out_hidden && <Line icon={Info}><b>Will lose access:</b> people who have access only through the current parent project.</Line>}
      <Line icon={Check}>Its team, work items, pages and files are not changed.{subs > 0 && ` ${plural(subs, "sub-project")} will also be moved.`}</Line>
    </ul></div>
  );
}

const Line = ({ icon: Icon, children }: { icon: typeof Info; children: React.ReactNode }) => <li className="flex gap-1.5"><Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" /><span className="min-w-0 wrap-anywhere">{children}</span></li>;
