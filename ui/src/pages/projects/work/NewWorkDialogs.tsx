import { useState } from "react";
import { CalendarDays, Infinity as Endless } from "lucide-react";
import { useCreateEpic, useCreateItem, type Epic, type WorkItem } from "@/api/portal/hooks/work";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { errorText } from "../projectFormat";

// The create dialogs of the Work tab (#3260). A new work item goes into
// Ongoing work unless another epic is picked; a new epic is dated, open until
// it is closed, or ongoing, with no due date, active until it is archived; it
// is owned by whoever adds it unless another person is named.

const SELECT = "h-9 w-full rounded-md border bg-background px-2 text-sm";

/** ongoing is the epic a new work item goes into when none is picked. */
export function ongoing(epics: Epic[]): Epic | undefined {
  return epics.find((e) => e.perpetual && e.status === "active") ?? epics.find((e) => e.status === "open" || e.status === "active");
}

/** NewItemDialog adds a work item to a project. */
export function NewItemDialog({
  project,
  epics,
  team,
  epic: startEpic,
  onClose,
  onCreated,
}: {
  project: string;
  epics: Epic[];
  team: string[];
  epic?: string;
  onClose: () => void;
  onCreated: (it: WorkItem) => void;
}) {
  const add = useCreateItem(project);
  const open = epics.filter((e) => e.status === "open" || e.status === "active");
  const [title, setTitle] = useState("");
  const [epic, setEpic] = useState(startEpic ?? ongoing(open)?.id ?? "");
  const [assignee, setAssignee] = useState("");
  const [due, setDue] = useState("");
  const [text, setText] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const ready = title.trim() !== "" && !add.isPending;
  const submit = () =>
    add.mutate(
      { title: title.trim(), ...(epic && { epic }), ...(assignee && { assignee }), ...(due && { due }), ...(text.trim() && { text: text.trim() }) },
      {
        onSuccess: (it) => {
          onClose();
          onCreated(it);
        },
        onError: (e) => setFailure(errorText(e, "The work item could not be added")),
      },
    );
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>New work item</DialogTitle>
          <DialogDescription>It starts in Backlog. Change any property later where it is shown.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="work-title">Title</Label>
            <Input id="work-title" autoFocus value={title} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <Label htmlFor="work-epic">Epic</Label>
              <select id="work-epic" className={SELECT} value={epic} onChange={(e) => setEpic(e.target.value)}>
                {open.map((e) => (
                  <option key={e.id} value={e.id}>
                    {e.title}
                  </option>
                ))}
              </select>
            </div>
            <PersonSelect id="work-assignee" label="Assignee" none="Nobody" team={team} value={assignee} onChange={setAssignee} />
            <div className="space-y-1">
              <Label htmlFor="work-due">Due</Label>
              <Input id="work-due" type="date" value={due} onChange={(e) => setDue(e.target.value)} />
            </div>
          </div>
          <div className="space-y-1">
            <Label htmlFor="work-text">
              Description <span className="font-normal text-muted-foreground">(optional)</span>
            </Label>
            <Textarea id="work-text" rows={4} value={text} onChange={(e) => setText(e.target.value)} placeholder="Markdown" />
          </div>
          <Failure text={failure} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!ready} onClick={submit}>
            Create work item
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const KINDS = [
  { ongoing: false, label: "Dated", help: "Has a due date. Open, then closed.", Icon: CalendarDays },
  { ongoing: true, label: "Ongoing", help: "No due date. Active or archived.", Icon: Endless },
];

/** NewEpicDialog adds an epic to a project, dated or ongoing. */
export function NewEpicDialog({
  project,
  team,
  ongoing: startOngoing = false,
  onClose,
  onCreated,
}: {
  project: string;
  team: string[];
  ongoing?: boolean;
  onClose: () => void;
  onCreated: (e: Epic) => void;
}) {
  const add = useCreateEpic(project);
  const [ongoing, setOngoing] = useState(startOngoing);
  const [title, setTitle] = useState("");
  const [owner, setOwner] = useState("");
  const [due, setDue] = useState("");
  const [text, setText] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const ready = title.trim() !== "" && !add.isPending;
  const submit = () =>
    add.mutate(
      { title: title.trim(), ...(ongoing ? { ongoing: true } : due && { due }), ...(owner && { owner }), ...(text.trim() && { text: text.trim() }) },
      {
        onSuccess: (e) => {
          onClose();
          onCreated(e);
        },
        onError: (e) => setFailure(errorText(e, "The epic could not be added")),
      },
    );
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>New epic</DialogTitle>
          <DialogDescription>Its work items count toward its progress.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="epic-title">Title</Label>
            <Input id="epic-title" autoFocus value={title} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <fieldset className="space-y-1">
            <legend className="mb-1 text-sm font-medium">Kind</legend>
            <div className="grid grid-cols-2 gap-2">
              {KINDS.map((k) => (
                <label key={k.label} className={`flex flex-col gap-0.5 rounded-md border p-2.5 ${ongoing === k.ongoing ? "border-primary bg-muted/40" : ""}`}>
                  <span className="flex items-center gap-1.5 text-sm font-medium">
                    <input type="radio" name="epic-kind" checked={ongoing === k.ongoing} onChange={() => setOngoing(k.ongoing)} />
                    <k.Icon className="size-3.5" aria-hidden="true" />
                    {k.label}
                  </span>
                  <span className="text-xs text-muted-foreground">{k.help}</span>
                </label>
              ))}
            </div>
          </fieldset>
          <div className="grid gap-3 sm:grid-cols-2">
            <PersonSelect id="epic-owner" label="Owner" none="Me" team={team} value={owner} onChange={setOwner} />
            {!ongoing && (
              <div className="space-y-1">
                <Label htmlFor="epic-due">Due</Label>
                <Input id="epic-due" type="date" value={due} onChange={(e) => setDue(e.target.value)} />
              </div>
            )}
          </div>
          <div className="space-y-1">
            <Label htmlFor="epic-text">
              Description <span className="font-normal text-muted-foreground">(optional)</span>
            </Label>
            <Textarea id="epic-text" rows={4} value={text} onChange={(e) => setText(e.target.value)} placeholder="Markdown" />
          </div>
          <Failure text={failure} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!ready} onClick={submit}>
            Create epic
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** PersonSelect picks a person on the project's team. */
export function PersonSelect({ id, label, none, team, value, onChange }: { id: string; label: string; none: string; team: string[]; value: string; onChange: (v: string) => void }) {
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <select id={id} className={SELECT} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{none}</option>
        {team.map((m) => (
          <option key={m} value={m}>
            {m}
          </option>
        ))}
      </select>
    </div>
  );
}

function Failure({ text }: { text: string | null }) {
  if (!text) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{text}</AlertDescription>
    </Alert>
  );
}
