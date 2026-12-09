import { useState } from "react";
import { useCreateProject, useProjectFields, type ProjectSummary } from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { FieldInput } from "./FieldInput";
import { errorText } from "./projectFormat";

// NewProjectDialog starts a project (#2892): its name, what it is for, the
// project it sits under (one the caller is Member or Lead of), and the fields
// an administrator defined for every project. The caller becomes its Lead and
// a brief page is made for it.
export function NewProjectDialog({
  projects,
  parent: fixedParent,
  onClose,
  onCreated,
}: {
  projects: ProjectSummary[];
  parent?: string;
  onClose: () => void;
  onCreated: (id: string) => void;
}) {
  const create = useCreateProject();
  const fields = useProjectFields();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [parent, setParent] = useState(fixedParent ?? "");
  const [values, setValues] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState<string | null>(null);
  const parents = projects.filter((p) => p.role === "lead" || p.role === "member");

  const submit = () => {
    setFailure(null);
    const set = Object.fromEntries(Object.entries(values).filter(([, v]) => v.trim() !== ""));
    create.mutate(
      { name: name.trim(), description: description.trim(), parent: parent || undefined, fields: set },
      { onSuccess: (p) => onCreated(p.id), onError: (e) => setFailure(errorText(e, "The project could not be created")) },
    );
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>New project</DialogTitle>
          <DialogDescription>You become its Lead. Add the team once it is made.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="project-name">Name</Label>
            <Input id="project-name" value={name} maxLength={120} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="project-description">What it is for</Label>
            <Textarea id="project-description" rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
          </div>
          {!fixedParent && parents.length > 0 && (
            <div className="space-y-1">
              <Label htmlFor="project-parent">Part of</Label>
              <select id="project-parent" className="h-9 w-full rounded-md border bg-background px-2 text-sm" value={parent} onChange={(e) => setParent(e.target.value)}>
                <option value="">No parent project</option>
                {parents.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </div>
          )}
          {(fields.data?.fields ?? []).map((f) => (
            <div key={f.id} className="space-y-1">
              <Label htmlFor={`field-${f.id}`}>
                {f.label}
                {f.required && <span className="text-muted-foreground"> (required)</span>}
              </Label>
              <FieldInput field={f} value={values[f.id] ?? ""} onChange={(v) => setValues({ ...values, [f.id]: v })} />
              {f.help && <p className="text-xs text-muted-foreground">{f.help}</p>}
            </div>
          ))}
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={!name.trim() || create.isPending}>
            Create project
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
