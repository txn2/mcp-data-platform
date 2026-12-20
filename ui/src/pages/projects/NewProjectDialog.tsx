import { useState } from "react";
import { useAttributeGroups, type AttributeChanges, type AttributeDefinition, type AttributeGroup } from "@/api/portal/hooks/attributes";
import { useCreateProject, type ProjectSummary } from "@/api/portal/hooks/projects";
import { AttributeEditor } from "@/components/attributes/AttributeEditor";
import { ManagersLock } from "@/components/attributes/AttributeValues";
import { sentEntries, type Draft, type EditableAttribute } from "@/components/attributes/attributeDraft";
import { attributeRef } from "@/components/attributes/attributeFormat";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { errorText } from "./projectFormat";

// NewProjectDialog starts a project (#2892): its name, what it is for, the
// project it sits under (one the caller is Member or Lead of), and the
// attributes every project carries (#3156). The caller becomes its Lead and
// a brief page is made for it.

/** offered is an attribute's options as a new project chooses from them: none that is retired. */
const offered = (a: AttributeDefinition): EditableAttribute => ({ ...a, options: (a.options ?? []).filter((o) => !o.retired) });

/** filledIn is what was typed, by group and attribute, nothing for a group left empty. */
function filledIn(groups: AttributeGroup[], draft: Draft): AttributeChanges {
  const out: AttributeChanges = {};
  for (const g of groups) {
    for (const a of g.attributes) {
      const value = sentEntries(a, draft[attributeRef(g.key, a.key)] ?? []);
      if (value !== null) (out[g.key] ??= {})[a.key] = value;
    }
  }
  return out;
}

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
  const groups = (useAttributeGroups("project").data ?? []).filter((g) => g.on_every_project && g.attributes.length > 0);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [parent, setParent] = useState(fixedParent ?? "");
  const [draft, setDraft] = useState<Draft>({});
  const [failure, setFailure] = useState<string | null>(null);
  const parents = projects.filter((p) => p.role === "lead" || p.role === "member");

  const submit = () => {
    setFailure(null);
    create.mutate(
      { name: name.trim(), description: description.trim(), parent: parent || undefined, attributes: filledIn(groups, draft) },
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
          {groups.map((g) => (
            <fieldset key={g.key} className="space-y-3 border-t pt-3">
              <legend className="sr-only">{g.label}</legend>
              <p aria-hidden className="text-sm font-semibold">
                {g.label}
              </p>
              {g.attributes.map((a) => {
                const ref = attributeRef(g.key, a.key);
                return (
                  <div key={ref} className="space-y-1">
                    <div className="flex items-center">
                      <Label htmlFor={`new-${ref}`}>{a.label}</Label>
                      {a.required && <span className="ml-1 text-sm text-muted-foreground">(required)</span>}
                      {a.visibility === "managers" && <ManagersLock />}
                    </div>
                    <AttributeEditor attribute={offered(a)} id={`new-${ref}`} entries={draft[ref] ?? []} onChange={(entries) => setDraft({ ...draft, [ref]: entries })} />
                    {a.help && <p className="text-xs text-muted-foreground">{a.help}</p>}
                  </div>
                );
              })}
            </fieldset>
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
