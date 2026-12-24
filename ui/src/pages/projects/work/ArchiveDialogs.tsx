import { useState } from "react";
import { useArchiveClosedBefore, useArchiveItems, useClosedBefore, type WorkItem } from "@/api/portal/hooks/work";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { errorText } from "../projectFormat";
import { daysAgo, itemCount } from "./workModel";

// The two ways a Lead archives from the board (#3575): one card, and every
// item closed before a date, with how many shown before it happens.

function Refused({ text }: { text: string | null }) {
  if (!text) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{text}</AlertDescription>
    </Alert>
  );
}

/** ArchiveItemDialog confirms archiving one work item. */
export function ArchiveItemDialog({ item, onClose, onDone }: { item: WorkItem; onClose: () => void; onDone: (said: string) => void }) {
  const archive = useArchiveItems(item.project, "archive");
  const [failure, setFailure] = useState<string | null>(null);
  const submit = () => {
    setFailure(null);
    archive.mutate([item.reference], {
      onSuccess: (res) => (res.refused[0] ? setFailure(res.refused[0].reason) : onDone(`${item.reference} archived.`)),
      onError: (e) => setFailure(errorText(e, "The work item was not archived.")),
    });
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Archive {item.reference}</DialogTitle>
          <DialogDescription>{item.title}</DialogDescription>
        </DialogHeader>
        <p className="text-sm">It leaves the board, the list and My work. Its text, properties and discussion can be read but not changed until a Lead restores it from the Archive.</p>
        <Refused text={failure} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={archive.isPending} onClick={submit}>
            {archive.isPending ? "Archiving…" : "Archive"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** ClosedBeforeDialog archives every work item closed before a date, saying how many first. */
export function ClosedBeforeDialog({ project, onClose, onDone }: { project: string; onClose: () => void; onDone: (said: string) => void }) {
  // The board shows the last 14 days, so what it already leaves out is the first offer.
  const [date, setDate] = useState(() => daysAgo(14));
  const counted = useClosedBefore(project, date);
  const archive = useArchiveClosedBefore(project);
  const count = counted.data?.count ?? 0;
  const failure = archive.error ?? counted.error;
  const submit = () => archive.mutate({ date, count }, { onSuccess: (res) => onDone(`${itemCount(res.count)} archived.`) });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Archive closed work items</DialogTitle>
          <DialogDescription>They leave the board and the list, and still count in their epic's progress.</DialogDescription>
        </DialogHeader>
        <label className="flex flex-col gap-1 text-sm">
          <span className="font-medium">Closed before</span>
          <Input
            type="date"
            value={date}
            onChange={(e) => {
              archive.reset();
              setDate(e.target.value);
            }}
          />
          <span className="text-xs text-muted-foreground">Items closed on this date (UTC) stay on the board.</span>
        </label>
        <p role="status" className="text-sm">
          {countText(date, counted.data?.count)}
        </p>
        <Refused text={failure && errorText(failure, "Nothing was archived.")} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={count === 0 || counted.isFetching || archive.isPending} onClick={submit}>
            {archive.isPending ? "Archiving…" : count > 0 ? `Archive ${itemCount(count)}` : "Archive"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function countText(date: string, count: number | undefined): string {
  if (!date) return "Pick a date.";
  if (count === undefined) return "Counting…";
  if (count === 0) return "No work items were closed before this date.";
  return `${itemCount(count)} closed before this date.`;
}
