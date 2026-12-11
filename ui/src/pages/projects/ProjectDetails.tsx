import { useState } from "react";
import {
  atLeast,
  useDeleteProject,
  useProjects,
  useRelateProject,
  useUnrelateProject,
  useUpdateProject,
  type ProjectFieldValue,
  type ProjectView,
} from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { FieldInput } from "./FieldInput";
import { NewProjectDialog } from "./NewProjectDialog";
import { errorText } from "./projectFormat";

// ProjectDetails is what a project is and where it sits (#2892): its name,
// what it is for, the fields an administrator defined, the project above it,
// its sub-projects and related projects, and archive and delete. Members set
// the description and team fields; the rest is a Lead's.
export function ProjectDetails({ view, onNavigate }: { view: ProjectView; onNavigate: (path: string) => void }) {
  const lead = atLeast(view, "lead");
  const member = atLeast(view, "member");
  const update = useUpdateProject(view.id);
  const [name, setName] = useState(view.name);
  const [description, setDescription] = useState(view.description);
  const [values, setValues] = useState<Record<string, string>>(Object.fromEntries(view.fields.filter((f) => !f.hidden).map((f) => [f.id, f.value])));
  const [failure, setFailure] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [creatingChild, setCreatingChild] = useState(false);
  const fail = (e: unknown) => setFailure(errorText(e, "The project could not be changed"));

  const save = () => {
    setFailure(null);
    setSaved(false);
    update.mutate(changes(view, lead, name, description, values), { onSuccess: () => setSaved(true), onError: fail });
  };
  const open = (id?: string) => id && onNavigate(`/projects/${encodeURIComponent(id)}`);

  return (
    <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
      <section aria-labelledby="details-about" className="space-y-3 rounded-xl border bg-card p-5">
        <h2 id="details-about" className="text-[15px] font-semibold">
          About this project
        </h2>
        <div className="space-y-1">
          <Label htmlFor="details-name">Name</Label>
          <Input id="details-name" value={name} disabled={!lead} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="space-y-1">
          <Label htmlFor="details-description">What it is for</Label>
          <Textarea id="details-description" rows={3} value={description} disabled={!member} onChange={(e) => setDescription(e.target.value)} />
        </div>
        {view.fields.map((f) => (
          <FieldRow key={f.id} field={f} editable={member} value={values[f.id] ?? ""} onChange={(v) => setValues({ ...values, [f.id]: v })} />
        ))}
        {failure && (
          <Alert variant="destructive">
            <AlertDescription>{failure}</AlertDescription>
          </Alert>
        )}
        {member && (
          <div className="flex items-center gap-3">
            <Button size="sm" onClick={save} disabled={update.isPending}>
              Save
            </Button>
            {saved && <span className="text-sm text-muted-foreground">Saved</span>}
          </div>
        )}
      </section>
      <div className="space-y-4">
        <section aria-labelledby="details-place" className="space-y-2 rounded-xl border bg-card p-4">
          <h2 id="details-place" className="text-[15px] font-semibold">
            Part of
          </h2>
          <ParentLink view={view} open={open} />
          {lead && <MoveControl view={view} onError={fail} />}
        </section>
        <section aria-labelledby="details-children" className="space-y-2 rounded-xl border bg-card p-4">
          <h2 id="details-children" className="text-[15px] font-semibold">
            Sub-projects
          </h2>
          {view.children.length === 0 && <p className="text-sm text-muted-foreground">None</p>}
          <ul className="space-y-1">
            {view.children.map((c) => (
              <li key={c.id}>
                <button type="button" className="text-sm text-primary hover:underline" onClick={() => open(c.id)}>
                  {c.name}
                </button>
                {c.status === "archived" && (
                  <Badge variant="secondary" className="ml-2">
                    Archived
                  </Badge>
                )}
              </li>
            ))}
          </ul>
          {member && (
            <Button variant="outline" size="sm" onClick={() => setCreatingChild(true)}>
              New sub-project
            </Button>
          )}
        </section>
        <Related view={view} open={open} onError={fail} />
        {lead && <Lifecycle view={view} onNavigate={onNavigate} onError={fail} />}
      </div>
      {creatingChild && <NewProjectDialog projects={[]} parent={view.id} onClose={() => setCreatingChild(false)} onCreated={(id) => open(id)} />}
    </div>
  );
}

function ParentLink({ view, open }: { view: ProjectView; open: (id?: string) => void }) {
  if (!view.parent) return <p className="text-sm text-muted-foreground">No parent project</p>;
  if (!view.parent.id) return <p className="text-sm text-muted-foreground">A project you are not on</p>;
  return (
    <button type="button" className="text-sm text-primary hover:underline" onClick={() => open(view.parent!.id)}>
      {view.parent.name}
    </button>
  );
}

function FieldRow({ field: f, editable, value, onChange }: { field: ProjectFieldValue; editable: boolean; value: string; onChange: (v: string) => void }) {
  let control;
  if (f.hidden) control = <p className="text-sm text-muted-foreground">Set to a connection you cannot see</p>;
  else if (editable) control = <FieldInput field={f} value={value} onChange={onChange} />;
  else control = <p className="text-sm">{f.value || "—"}</p>;
  return (
    <div className="space-y-1">
      <Label htmlFor={`field-${f.id}`}>
        {f.label}
        {f.visibility === "leads" && <span className="text-muted-foreground"> (Leads only)</span>}
      </Label>
      {control}
      {f.help && <p className="text-xs text-muted-foreground">{f.help}</p>}
    </div>
  );
}

/** changes is the patch a Save sends: only what differs from the project. */
export function changes(view: Pick<ProjectView, "name" | "description" | "fields">, lead: boolean, name: string, description: string, values: Record<string, string>) {
  const fields = Object.fromEntries(Object.entries(values).filter(([id, v]) => v !== (view.fields.find((f) => f.id === id)?.value ?? "")));
  return {
    ...(lead && name.trim() !== view.name ? { name: name.trim() } : {}),
    ...(description !== view.description ? { description } : {}),
    ...(Object.keys(fields).length ? { fields } : {}),
  };
}

function MoveControl({ view, onError }: { view: ProjectView; onError: (e: unknown) => void }) {
  const { data } = useProjects("active");
  const update = useUpdateProject(view.id);
  const choices = (data?.projects ?? []).filter((p) => p.id !== view.id && (p.role === "lead" || p.role === "member"));
  return (
    <select
      aria-label="Move under another project"
      className="h-8 w-full rounded-md border bg-background px-2 text-sm"
      value={view.parent?.id ?? ""}
      onChange={(e) => update.mutate({ parent: e.target.value }, { onError })}
    >
      <option value="">No parent project</option>
      {view.parent?.id && !choices.some((c) => c.id === view.parent!.id) && <option value={view.parent.id}>{view.parent.name}</option>}
      {choices.map((p) => (
        <option key={p.id} value={p.id}>
          {p.name}
        </option>
      ))}
    </select>
  );
}

function Related({ view, open, onError }: { view: ProjectView; open: (id?: string) => void; onError: (e: unknown) => void }) {
  const lead = atLeast(view, "lead");
  const { data } = useProjects("any");
  const relate = useRelateProject(view.id);
  const unrelate = useUnrelateProject(view.id);
  const [other, setOther] = useState("");
  const [label, setLabel] = useState("");
  const choices = (data?.projects ?? []).filter((p) => p.id !== view.id && !view.related.some((r) => r.id === p.id));
  return (
    <section aria-labelledby="details-related" className="space-y-2 rounded-xl border bg-card p-4">
      <h2 id="details-related" className="text-[15px] font-semibold">
        Related projects
      </h2>
      {view.related.length === 0 && <p className="text-sm text-muted-foreground">None</p>}
      <ul className="space-y-1">
        {view.related.map((r) => (
          <li key={r.id} className="flex items-center justify-between gap-2 text-sm">
            <span>
              <button type="button" className="text-primary hover:underline" onClick={() => open(r.id)}>
                {r.name}
              </button>
              {r.label && <span className="text-muted-foreground"> · {r.label}</span>}
            </span>
            {lead && (
              <Button variant="ghost" size="sm" aria-label={`Unrelate ${r.name}`} onClick={() => unrelate.mutate(r.id!, { onError })}>
                Remove
              </Button>
            )}
          </li>
        ))}
      </ul>
      {lead && choices.length > 0 && (
        <div className="space-y-2">
          <select aria-label="Project to relate" className="h-8 w-full rounded-md border bg-background px-2 text-sm" value={other} onChange={(e) => setOther(e.target.value)}>
            <option value="">Choose a project</option>
            {choices.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
          <Input aria-label="How they relate" placeholder="How they relate (optional)" value={label} onChange={(e) => setLabel(e.target.value)} />
          <Button
            size="sm"
            variant="outline"
            disabled={!other}
            onClick={() =>
              relate.mutate(
                { other, label: label.trim() },
                {
                  onSuccess: () => {
                    setOther("");
                    setLabel("");
                  },
                  onError,
                },
              )
            }
          >
            Relate
          </Button>
        </div>
      )}
    </section>
  );
}

function Lifecycle({ view, onNavigate, onError }: { view: ProjectView; onNavigate: (path: string) => void; onError: (e: unknown) => void }) {
  const update = useUpdateProject(view.id);
  const remove = useDeleteProject();
  const [confirm, setConfirm] = useState(false);
  const archived = view.status === "archived";
  return (
    <section aria-labelledby="details-lifecycle" className="space-y-2 rounded-xl border bg-card p-4">
      <h2 id="details-lifecycle" className="text-[15px] font-semibold">
        Archive or delete
      </h2>
      <p className="text-xs text-muted-foreground">An archived project keeps everything and leaves the default list. Deleting removes the project, its team, its pages and any access its team has to a site. Linked items stay where they are, and its Resources stay for administrators to move.</p>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={() => update.mutate({ status: archived ? "active" : "archived" }, { onError })}>
          {archived ? "Restore" : "Archive"}
        </Button>
        {confirm ? (
          <>
            <Button size="sm" variant="destructive" onClick={() => remove.mutate(view.id, { onSuccess: () => onNavigate("/projects"), onError })}>
              Delete for good
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setConfirm(false)}>
              Cancel
            </Button>
          </>
        ) : (
          <Button size="sm" variant="outline" onClick={() => setConfirm(true)}>
            Delete
          </Button>
        )}
      </div>
    </section>
  );
}
