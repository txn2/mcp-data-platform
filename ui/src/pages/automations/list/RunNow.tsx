import { useState } from "react";

import { useRunNow } from "@/api/automations/list";
import type { ListedAutomation } from "@/api/automations/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { quoted, titleOf, whyNot } from "../words";

/** Asked before one run is started from the list. An automation that needs values is run from its own page. */
export function RunNow({ automation: a, onClose, onOpen }: { automation: ListedAutomation; onClose: () => void; onOpen: () => void }) {
  const run = useRunNow();
  const [asks, setAsks] = useState(false);
  const besides = a.schedules.length > 0 ? "its schedule" : "its other starts";
  const start = async () => {
    const refused = await run.mutateAsync(a.id).then(() => null, (err: { status?: number }) => err);
    if (refused) {
      setAsks(refused.status === 400);
      throw new Error(`The automation did not start. ${whyNot(refused)}`);
    }
    onClose();
    toast({ text: `${quoted(titleOf(a), 40)} is running` });
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Run ${quoted(titleOf(a), 80)} now?`}
      description={
        a.cannot_run ? <p>It cannot run: {a.cannot_run}</p> : (
          <>
            <p>It runs once{a.starts.length > 0 && `, in addition to ${besides}`}, and can change data as usual.</p>
            {a.state === "running" && <p className="mt-2">It is running at the moment. The new run starts now and works at the same time.</p>}
          </>
        )
      }
      blocked={Boolean(a.cannot_run)}
      confirmLabel="Run now"
      busyLabel="Starting…"
      other={asks ? { label: "Fill in its values", onPress: onOpen } : undefined}
      onConfirm={start}
    />
  );
}
