import { useState } from "react";
import { useSaveGroup, type AlikeName, type GroupInput } from "@/api/portal/hooks/attributeAdmin";
import { ATTRIBUTE_KINDS, type AttributeGroup, type AttributeKind } from "@/api/portal/hooks/attributes";
import { KINDS } from "@/components/attributes/attributeFormat";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { errorText } from "@/pages/projects/projectFormat";
import { AlikeDialog } from "./AlikeDialog";
import { alikeNames } from "./catalogWords";

/** The kinds whose readers are everyone signed in. */
const EVERYONE: AttributeKind[] = ["application", "automation"];

const BLANK: GroupInput = { label: "", description: "", visibility: "readers", kinds: ["project"], on_every_project: false };

/** inputOf is a group as its boxes hold it. */
function inputOf(group?: AttributeGroup): GroupInput {
  const { label, description, visibility, kinds, on_every_project } = { ...BLANK, ...group };
  return { label, description, visibility, kinds, on_every_project };
}

// GroupDialog makes or changes a group of attributes (#3156, #3157): its name,
// what it is for, which kinds of work can carry it, and whether every project
// does.
export function GroupDialog({ group, onClose, onUse }: { group?: AttributeGroup; onClose: () => void; onUse: (name: AlikeName) => void }) {
  const save = useSaveGroup();
  const [input, setInput] = useState(() => inputOf(group));
  const set = (patch: Partial<GroupInput>) => setInput({ ...input, ...patch });
  const submit = (isNew?: boolean) =>
    save.mutate({ key: group?.key, input: { ...input, label: input.label.trim(), description: input.description.trim(), ...(isNew ? { new: true } : {}) } }, { onSuccess: onClose });
  const alike = alikeNames(save.error);
  const onProjects = input.kinds.includes("project");

  if (alike) return <AlikeDialog adding={input.label.trim()} names={alike} saving={save.isPending} onUse={onUse} onCreate={() => submit(true)} onClose={save.reset} />;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{group ? `Edit group: ${group.label}` : "New group"}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-1">
            <Label htmlFor="group-name">Name</Label>
            <Input id="group-name" value={input.label} onChange={(e) => set({ label: e.target.value })} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="group-description">Description</Label>
            <Input id="group-description" value={input.description} onChange={(e) => set({ description: e.target.value })} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="group-visibility">Who sees new attributes</Label>
            <select
              id="group-visibility"
              className="h-9 w-full rounded-md border bg-background px-2 text-sm"
              value={input.visibility}
              onChange={(e) => set({ visibility: e.target.value as GroupInput["visibility"] })}
            >
              <option value="readers">Readers</option>
              <option value="managers">Managers</option>
            </select>
            <p className="text-xs text-muted-foreground">On a project, Readers are its whole team. Managers are its Leads and administrators.</p>
          </div>
          <KindsTable group={group} kinds={input.kinds} onChange={(kinds) => set({ kinds, on_every_project: input.on_every_project && kinds.includes("project") })} />
          {onProjects && (
            <label className="flex items-start gap-2 text-sm">
              <input type="checkbox" className="mt-0.5" checked={input.on_every_project} onChange={(e) => set({ on_every_project: e.target.checked })} />
              <span>
                On every project
                <span className="block text-xs text-muted-foreground">Otherwise a Lead adds it to the projects it fits.</span>
              </span>
            </label>
          )}
          {save.error && (
            <Alert variant="destructive">
              <AlertDescription>{errorText(save.error, "The group could not be saved")}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!input.label.trim() || input.kinds.length === 0 || save.isPending} onClick={() => submit()}>
            {group ? "Save" : "Create"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** KindsTable is the kinds a group applies to, with who reads each and how many hold a value now. */
function KindsTable({ group, kinds, onChange }: { group?: AttributeGroup; kinds: AttributeKind[]; onChange: (kinds: AttributeKind[]) => void }) {
  const toggle = (k: AttributeKind) => onChange(ATTRIBUTE_KINDS.filter((x) => (x === k ? !kinds.includes(k) : kinds.includes(x))));
  const left = (group?.kinds ?? []).filter((k) => !kinds.includes(k) && (group?.uses?.[k] ?? 0) > 0);
  return (
    <fieldset className="space-y-2">
      <legend className="mb-1 text-sm font-medium">Applies to</legend>
      <div className="overflow-hidden rounded-lg border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Kind</TableHead>
              <TableHead>Readers are</TableHead>
              {group && <TableHead>Hold a value</TableHead>}
            </TableRow>
          </TableHeader>
          <TableBody>
            {ATTRIBUTE_KINDS.map((k) => (
              <TableRow key={k}>
                <TableCell>
                  <label className="flex items-center gap-2">
                    <input type="checkbox" checked={kinds.includes(k)} onChange={() => toggle(k)} />
                    {KINDS[k].many}
                  </label>
                </TableCell>
                <TableCell className="whitespace-normal text-xs text-muted-foreground">{KINDS[k].readers}</TableCell>
                {group && <TableCell className="tabular-nums">{group.uses?.[k]?.toLocaleString()}</TableCell>}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {kinds.some((k) => EVERYONE.includes(k)) && (
        <Alert variant="warning">
          <AlertTitle>Everyone signed in reads an application&apos;s and an automation&apos;s attributes</AlertTitle>
          <AlertDescription>Set a rate or a person&apos;s contact details to Managers.</AlertDescription>
        </Alert>
      )}
      {left.map((k) => (
        <Alert key={k} variant="warning">
          <AlertTitle>{heldBy(group!, k)}</AlertTitle>
          <AlertDescription>They keep them, and the group no longer shows on {KINDS[k].nouns}.</AlertDescription>
        </Alert>
      ))}
    </fieldset>
  );
}

function heldBy(group: AttributeGroup, k: AttributeKind): string {
  const n = group.uses?.[k] ?? 0;
  return n === 1 ? `1 ${KINDS[k].noun} holds values` : `${n.toLocaleString()} ${KINDS[k].nouns} hold values`;
}
