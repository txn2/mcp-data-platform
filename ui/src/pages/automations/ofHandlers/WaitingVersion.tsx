import { useState } from "react";

import { saveHandler, type OfHandler } from "@/api/automations/of";
import { useHandlerWork } from "@/api/automations/schedules";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { SavedSince, sayNewer, useIsShown } from "../parts/SavedSince";
import { useReadVersion } from "../parts/useReadVersion";
import { linkTo, toAutomation } from "../routes";
import { toShown } from "../versions/versionLinks";
import { whyNot } from "../words";
import { isOnCalls, kindName, nameOfHandler } from "./handlerWords";

// A policy, a transform or a watch works on the calls of other people, so an
// administrator approves each version before it does (#3409).

const UNTIL: Partial<Record<OfHandler["type"], string>> = {
  policy: "calls that a policy fits wait for an administrator or are refused",
  transform: "calls that a transform fits fail, or their answers are not changed",
  watch: "watches start no runs",
};

function sayUntil(running: number, on: OfHandler[]): string {
  if (running) return `Calls on connections use version ${sayCount(running)} until then.`;
  const parts = [...new Set(on.filter((h) => h.enabled).map((h) => UNTIL[h.type]))].filter(Boolean);
  return parts.length ? `Until then, ${parts.join("; ")}.` : "";
}

function Approve({ id, waiting, on, onClose }: { id: string; waiting: number; on: OfHandler[]; onClose: () => void }) {
  const work = useHandlerWork<unknown>();
  const { version, newer, caught } = useReadVersion(id, waiting);
  const shown = useIsShown(id, newer);
  const [first] = on;
  const yes = async () => {
    const refused = await work.mutateAsync(() => saveHandler(first!.handler, first!.version, { approve: true, version })).then(() => null, (err: unknown) => err);
    if (caught(refused)) return;
    if (refused) throw new Error(`The version was not approved. ${whyNot(refused)}`);
    onClose();
    toast({ text: `Version ${sayCount(version)} is approved. It is used from the next call.` });
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Approve version ${sayCount(version)}?`}
      description={
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
          {newer && <Note tone="warn">{sayNewer(newer)}</Note>}
          {newer && <SavedSince id={id} newer={newer} />}
          <div><p><b>It then runs with your rights, on calls of other people too:</b></p>
          <ul className="mt-1 list-disc pl-5">{on.map((h) => <li key={h.handler} className="wrap-anywhere">{nameOfHandler(h)} ({kindName(h.type)})</li>)}</ul></div>
        </div>
      }
      confirmLabel={`Approve version ${sayCount(version)}`}
      busyLabel="Approving…"
      checking={!shown}
      onConfirm={yes}
    />
  );
}

export function WaitingVersion({ one, handlers }: { one: One; handlers: OfHandler[] }) {
  const [asking, setAsking] = useState(false);
  const on = handlers.filter((h) => isOnCalls(h.type));
  const waiting = Math.max(0, ...on.map((h) => h.waiting_version ?? 0));
  if (waiting === 0) return null;
  const running = on[0]?.running_version ?? 0;
  const to = running ? toShown(one, { version: waiting, against: running }) : toAutomation(one.id, "source", one.base);
  return (
    <Note tone="warn" title={`Version ${sayCount(waiting)} waits for approval by an administrator.`}>
      It checks or changes calls that other people make. {sayUntil(running, on)}
      {one.admin && (
        <span className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-2">
          <Button type="button" variant="outline" onClick={() => setAsking(true)}>Approve version {sayCount(waiting)}…</Button>
          <ItemLink name={running ? "Show what changed" : "Show the code"} href={linkTo(to)} onOpen={() => one.go(to)} />
        </span>
      )}
      {asking && <Approve id={one.id} waiting={waiting} on={on} onClose={() => setAsking(false)} />}
    </Note>
  );
}
