import { useState } from "react";

import { useAutomationsChanged } from "@/api/automations/list";
import { bulkLooked, isOpen, markLooked, stopRun } from "@/api/automations/runs";
import type { ListedRun } from "@/api/automations/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import { LookedSheet } from "../parts/LookedSheet";
import type { Base } from "../routes";
import { RunSheet } from "../run/RunSheet";
import { quoted, titleOf, whyNot, type Navigate } from "../words";
import { hasFailed } from "./runWords";

// What is done with runs from a list or from one run's own page.

type Doing = { kind: "stop" | "look"; list: ListedRun[] } | { kind: "again"; run: ListedRun } | null;

const nameOf = (r: Pick<ListedRun, "automation">) => quoted(titleOf(r.automation), 80);

type Stoppable = Pick<ListedRun, "id" | "automation" | "result" | "schedule_id">;

export function StopQuestion({ list, onClose }: { list: Stoppable[]; onClose: () => void }) {
  const after = useAutomationsChanged();
  const [first] = list;
  const one = list.length === 1;
  const waits = one && first!.result === "queued";
  const stop = async () => {
    const done = await Promise.allSettled(list.map(stopRun));
    after();
    const failed = done.filter((d) => d.status === "rejected") as PromiseRejectedResult[];
    if (failed.length === list.length) throw new Error(`Nothing was stopped. ${whyNot(failed[0]!.reason)}`);
    onClose();
    const stopped = list.length - failed.length;
    toast({ text: `${one ? "The run stops now" : `${plural(stopped, "run")} stopped`}${failed.length > 0 ? `. ${plural(failed.length, "other")} had already ended` : ""}` });
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={one ? `Stop this run of ${nameOf(first!)}?` : `Stop ${plural(list.length, "run")}?`}
      description={
        <>
          <p>{waits ? "It has not started yet. It will not run." : `${one ? "It ends" : "They end"} now, before the work is finished. Data that ${one ? "it has" : "they have"} already written stays as it is.`}</p>
          {list.some((r) => r.schedule_id) && <p className="mt-2">The next planned run starts as usual.</p>}
        </>
      }
      destructive
      confirmLabel={one ? "Stop the run" : "Stop the runs"}
      busyLabel="Stopping…"
      onConfirm={stop}
    />
  );
}

function Looking({ list, asked, onClose }: { list: ListedRun[]; asked: number; onClose: () => void }) {
  const after = useAutomationsChanged();
  const [first] = list;
  const one = list.length === 1;
  const save = async (note: string) => {
    await (one ? markLooked(first!.automation.id, first!.id, note) : bulkLooked(list.map((r) => r.id), note));
    after();
    const rest = asked - list.length;
    toast({ text: `${one ? "The run is marked as looked at" : `${plural(list.length, "failed run")} marked as looked at`}${rest > 0 ? `. ${plural(rest, "other run")} ${rest === 1 ? "was" : "were"} not changed.` : ""}` });
  };
  return <LookedSheet about={one ? titleOf(first!.automation) : plural(list.length, "failed run")} note={one && first!.looked_at ? first!.note : ""} onSave={save} onClose={onClose} />;
}

export const canLook = (r: ListedRun) => hasFailed(r) && !r.works_again;

/** The actions, and the question or the sheet that is open. */
export function useRunDoing({ base, onNavigate, onStarted }: { base: Base; onNavigate: Navigate; onStarted?: (run: string) => void }) {
  const [doing, setDoing] = useState<Doing>(null);
  const [asked, setAsked] = useState(0);
  const close = () => setDoing(null);
  const start = (kind: "stop" | "look", list: ListedRun[], fits: (r: ListedRun) => boolean, none: string) => {
    const own = list.filter(fits);
    setAsked(list.length);
    if (own.length === 0) toast({ text: none });
    else setDoing({ kind, list: own });
  };
  const over = {
    stop: () => doing?.kind === "stop" && <StopQuestion list={doing.list} onClose={close} />,
    look: () => doing?.kind === "look" && <Looking list={doing.list} asked={asked} onClose={close} />,
    again: () => doing?.kind === "again" && (
      <RunSheet automation={doing.run.automation} earlier={{ id: doing.run.id, when: sayWhen(new Date(doing.run.started_at ?? doing.run.created_at)) }} base={base} onClose={close} onNavigate={onNavigate} onStarted={onStarted} />
    ),
  };
  return {
    stop: (list: ListedRun[]) => start("stop", list, (r) => isOpen(r.result) && r.result !== "waiting" && r.can_change, "None of these runs is running, or you may not stop them."),
    look: (list: ListedRun[]) => start("look", list, (r) => canLook(r) && r.can_change && (list.length === 1 || !r.looked_at), "None of these runs is a failure that needs attention."),
    again: (run: ListedRun) => setDoing({ kind: "again", run }),
    over: doing && over[doing.kind](),
  };
}
