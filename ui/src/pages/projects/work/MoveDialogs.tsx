import { useState } from "react";
import type { WorkItem, WorkOutcome, WorkPatch } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { StateIcon } from "./StateIcon";
import { STATE_LABEL } from "./workModel";

// The two moves that ask first (#3260): Blocked says what the item waits on, a
// reason or another work item, and Closed says whether it was done or dropped.

/** BlockedDialog asks what a work item moving to Blocked is waiting on. */
export function BlockedDialog({
  item,
  others,
  projectName,
  onCancel,
  onMove,
}: {
  item: WorkItem;
  others: WorkItem[];
  projectName: string;
  onCancel: () => void;
  onMove: (patch: WorkPatch) => void;
}) {
  const [by, setBy] = useState<"reason" | "item">("reason");
  const [reason, setReason] = useState("");
  const [search, setSearch] = useState("");
  const [picked, setPicked] = useState("");
  const q = search.trim().toLowerCase();
  const matches = others
    .filter((o) => o.id !== item.id && o.state !== "closed")
    .filter((o) => !q || o.title.toLowerCase().includes(q) || o.reference.toLowerCase().includes(q))
    .slice(0, 6);
  const ready = by === "reason" ? reason.trim() !== "" : picked !== "";
  const submit = () => onMove(by === "reason" ? { state: "blocked", blocked_reason: reason.trim() } : { state: "blocked", blocked_by: picked });
  return (
    <Dialog open onOpenChange={(o) => !o && onCancel()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Move {item.reference} to Blocked</DialogTitle>
          <DialogDescription>Say what it is waiting on. The reason shows on the card and in its discussion.</DialogDescription>
        </DialogHeader>
        <div className="space-y-2.5">
          <fieldset className={`space-y-2 rounded-md border p-3 ${by === "reason" ? "border-primary bg-muted/40" : ""}`}>
            <label className="flex items-center gap-2 text-sm font-medium">
              <input type="radio" name="blocked-by" checked={by === "reason"} onChange={() => setBy("reason")} />A reason
            </label>
            <Input aria-label="Reason" placeholder="For example: waiting on the vendor's API key" value={reason} onFocus={() => setBy("reason")} onChange={(e) => setReason(e.target.value)} />
          </fieldset>
          <fieldset className={`space-y-2 rounded-md border p-3 ${by === "item" ? "border-primary bg-muted/40" : ""}`}>
            <label className="flex items-center gap-2 text-sm font-medium">
              <input type="radio" name="blocked-by" checked={by === "item"} onChange={() => setBy("item")} />
              Another work item
            </label>
            <Input aria-label="Find a work item" placeholder="Search by title or reference" value={search} onFocus={() => setBy("item")} onChange={(e) => setSearch(e.target.value)} />
            <div role="listbox" aria-label={`Work items in ${projectName}`} className="space-y-0.5">
              {matches.map((o) => (
                <button
                  key={o.id}
                  type="button"
                  role="option"
                  aria-selected={picked === o.reference}
                  onClick={() => {
                    setBy("item");
                    setPicked(o.reference);
                  }}
                  className={`flex h-8 w-full items-center gap-2 rounded px-2 text-left text-sm ${picked === o.reference ? "bg-muted" : "hover:bg-muted/60"}`}
                >
                  <span className="font-mono text-xs text-muted-foreground">{o.reference}</span>
                  <span className="flex-1 truncate">{o.title}</span>
                  <StateIcon state={o.state} />
                  <span className="text-xs text-muted-foreground">{STATE_LABEL[o.state]}</span>
                </button>
              ))}
              {matches.length === 0 && <p className="px-2 text-xs text-muted-foreground">No open work item matches.</p>}
            </div>
          </fieldset>
          {!ready && <p className="text-xs text-muted-foreground">Give a reason or pick a work item to move it.</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onCancel}>
            Cancel
          </Button>
          <Button disabled={!ready} onClick={submit}>
            Move to Blocked
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** CloseDialog asks how a work item ends: done or dropped, with a note for its discussion. */
export function CloseDialog({ item, onCancel, onClose }: { item: WorkItem; onCancel: () => void; onClose: (patch: WorkPatch, note: string) => void }) {
  const [outcome, setOutcome] = useState<WorkOutcome>("done");
  const [note, setNote] = useState("");
  const options: { value: WorkOutcome; label: string; help: string }[] = [
    { value: "done", label: "Done", help: "The work is finished." },
    { value: "dropped", label: "Dropped", help: "It will not be done. Say why in the note." },
  ];
  return (
    <Dialog open onOpenChange={(o) => !o && onCancel()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Close {item.reference}</DialogTitle>
          <DialogDescription>{item.title}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <fieldset className="space-y-2">
            <legend className="mb-1.5 text-sm font-medium">Outcome</legend>
            {options.map((o) => (
              <label key={o.value} className={`flex flex-col gap-0.5 rounded-md border p-3 ${outcome === o.value ? "border-primary bg-muted/40" : ""}`}>
                <span className="flex items-center gap-2 text-sm font-medium">
                  <input type="radio" name="outcome" checked={outcome === o.value} onChange={() => setOutcome(o.value)} />
                  {o.label}
                </span>
                <span className="ml-6 text-xs text-muted-foreground">{o.help}</span>
              </label>
            ))}
          </fieldset>
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">
              Note <span className="font-normal text-muted-foreground">optional</span>
            </span>
            <Textarea aria-label="Note" value={note} onChange={(e) => setNote(e.target.value)} rows={3} />
          </label>
          <p className="text-xs text-muted-foreground">The note is added to the discussion.</p>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onCancel}>
            Cancel
          </Button>
          <Button onClick={() => onClose({ state: "closed", outcome }, note.trim())}>Close as {outcome === "done" ? "done" : "dropped"}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
