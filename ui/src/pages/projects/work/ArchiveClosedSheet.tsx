import { useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo, undoChange } from "@/api/changes";
import { useArchiveClosed, useClosedBefore, useWorkRefresh } from "@/api/portal/hooks/work";
import { DateField } from "@/components/ui/date-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { plural } from "@/lib/values";
import { dayFromNow, today } from "./workWords";

const AT_FIRST = 14;

const NotArchived = ({ error }: { error: Error }) => ((error as { status?: number }).status === 409
  ? <Note tone="warn" title="The number changed, and nothing was archived yet.">Look at it again before you archive.</Note>
  : <Note tone="error" title="Nothing was archived">{error.message}</Note>);

const Counted = ({ n }: { n?: number }) => (n === undefined ? "Counting…" : <><b>{plural(n, "work item")}</b> {n === 1 ? "was" : "were"} closed before this day.</>);

/** Archives everything that was closed before a day, once its number was seen (#3575). */
export function ArchiveClosedSheet({ project, onClose }: { project: string; onClose: () => void }) {
  const [day, setDay] = useState(dayFromNow(-AT_FIRST));
  const { data, isError, error, isFetching, refetch } = useClosedBefore(project, day);
  const archive = useArchiveClosed(project);
  const refresh = useWorkRefresh();
  const n = data?.closed_before === day ? data.count : undefined;
  const send = () => {
    if (!n) return;
    archive.mutate({ date: day, count: n }, {
      onSuccess: ({ count, undo }) => {
        onClose();
        toastWithUndo(`${plural(count, "work item")} archived`, undo && (() => undoChange(undo)), () => void refresh(project));
      },
      onError: () => void refetch(),
    });
  };
  return (
    <Sheet
      open
      kind="small"
      title="Archive closed items"
      dirty={false}
      busy={archive.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={archive.error && <NotArchived error={archive.error} />}
      footer={<SheetButtons busy={archive.isPending} doing="Archiving…" reason={n === 0 ? "No item was closed before this day." : undefined} onClose={onClose}>{n ? `Archive ${plural(n, "work item")}` : "Archive"}</SheetButtons>}
    >
      <DateField label="Closed before" required value={day} onChange={(v) => { setDay(v); archive.reset(); }} check={(v) => (v > today() ? "Choose a day that has passed." : "")} />
      <p role="status">
        {isError ? <span className="text-destructive">They could not be counted: {error.message}</span> : <Counted n={isFetching ? undefined : n} />}
      </p>
      <p className="text-muted-foreground">Items closed on the day itself stay. Archived items leave the board and the list, and still count in the progress of their epic. A Lead can restore them.</p>
    </Sheet>
  );
}
