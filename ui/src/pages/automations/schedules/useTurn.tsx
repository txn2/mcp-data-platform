import { useState } from "react";

import { bulkHandlers } from "@/api/automations/list";
import { removeSchedule, switchHandler, useHandlerWork } from "@/api/automations/schedules";
import { addHandler, readHandler } from "@/api/automations/of";
import type { Schedule } from "@/api/automations/types";
import { toastWithUndo, type BulkResult } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { useMayWrite } from "../parts/useMayWrite";
import { quoted, saySchedule, titleOf, whyNot } from "../words";
import { canSwitch } from "./ScheduleDetail";

// Pausing, resuming and removing schedules, with what each one means.

type Asked = { kind: "resume"; list: Schedule[] } | { kind: "remove"; schedule: Schedule; others: number } | null;

const nameOf = (s: Schedule) => quoted(titleOf(s.automation), 40);

function said(list: Schedule[], on: boolean, once: boolean, { applied, skipped }: BulkResult): string {
  const did = on ? "resumed" : "paused";
  if (list.length === 1 && applied.length === 1) return `The schedule of ${nameOf(list[0]!)} is ${on ? "on again" : "paused"}${once ? ". The automation runs once now" : ""}`;
  const rest = list.length - applied.length;
  const why = skipped[0] ? `: ${skipped[0].reason}` : "";
  return `${plural(applied.length, "schedule")} ${did}${rest > 0 ? `. ${plural(rest, "other")} ${rest === 1 ? "was" : "were"} not changed${why}` : ""}`;
}

function ResumeQuestion({ list, onClose, onYes }: { list: Schedule[]; onClose: () => void; onYes: () => Promise<void> }) {
  const due = list.filter((s) => s.runs_on_resume);
  const single = list.length === 1;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={single ? `Resume the schedule of ${nameOf(list[0]!)}?` : `Resume ${plural(list.length, "schedule")}?`}
      description={single
        ? <p>A run was due while the schedule was paused. The automation runs <b>once now</b>, and then at its next time.</p>
        : <p>For {plural(due.length, "schedule")}, a run was due during the pause. {due.length === 1 ? "This automation runs" : "These automations run"} <b>once now</b>, and then at the next time.</p>}
      confirmLabel="Resume and run once"
      busyLabel="Resuming…"
      onConfirm={onYes}
    />
  );
}

function RemoveQuestion({ schedule: s, others, onClose, onYes }: { schedule: Schedule; others: number; onClose: () => void; onYes: () => Promise<void> }) {
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Remove this schedule?"
      description={
        <>
          <p className="font-semibold wrap-anywhere">{titleOf(s.automation)}</p>
          <p>{saySchedule(s)}</p>
          <p className="mt-2">{others > 0 ? `The other ${others === 1 ? "schedule" : "schedules"} of this automation ${others === 1 ? "stays" : "stay"}.` : "The automation then runs only when someone starts it, or when something else starts it."}</p>
        </>
      }
      confirmLabel="Remove the schedule"
      busyLabel="Removing…"
      onConfirm={onYes}
    />
  );
}

/** What a page of schedules can do with them, and the question that is open. */
export function useTurn() {
  const work = useHandlerWork<unknown>();
  const writes = useMayWrite();
  const [asked, setAsked] = useState<Asked>(null);
  const close = () => setAsked(null);

  const put = async (list: Schedule[], on: boolean) => {
    const ids = list.map((s) => s.id);
    const result = (await work.mutateAsync(() => bulkHandlers(on ? "enable" : "disable", ids))) as BulkResult;
    const once = on && list.some((s) => s.runs_on_resume);
    toastWithUndo(said(list, on, once, result), result.applied.length ? () => work.mutateAsync(() => bulkHandlers(on ? "disable" : "enable", result.applied)) : undefined, () => undefined);
  };
  const turn = (list: Schedule[], on: boolean) => {
    const which = list.filter((s) => s.can_change && canSwitch(s) && (s.state === "paused") === on);
    if (which.length === 0) return toast({ text: `Nothing was changed. ${on ? "None of these schedules is paused, or you may not change them." : "None of these schedules is on, or you may not change them."}` });
    if (on && which.some((s) => s.runs_on_resume)) return setAsked({ kind: "resume", list: which });
    put(which, on).catch((err) => toast({ text: `Nothing was changed. ${whyNot(err)}` }));
  };
  const take = async (s: Schedule) => {
    const was = await readHandler(s.id);
    await work.mutateAsync(() => removeSchedule(s.id));
    const back = async () => {
      const { handler } = await addHandler(s.automation.id, { kind: "schedule", cron: was.cron, timezone: was.timezone, args: was.args ?? {}, ends_on: was.ends_on ?? "" });
      if (!was.enabled) await switchHandler(handler, false);
    };
    toastWithUndo(`A schedule of ${nameOf(s)} is removed`, writes ? () => work.mutateAsync(back) : undefined, () => undefined);
    close();
  };
  const question = asked && (asked.kind === "resume"
    ? <ResumeQuestion list={asked.list} onClose={close} onYes={() => put(asked.list, true).then(close)} />
    : <RemoveQuestion schedule={asked.schedule} others={asked.others} onClose={close} onYes={() => take(asked.schedule)} />);
  return { turn, remove: (schedule: Schedule, others: number) => setAsked({ kind: "remove", schedule, others }), question };
}
