import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { clearMemory, memoryKey, saveMemory, useMemory, type Memory } from "@/api/automations/files";
import { again } from "@/api/automations/keys";
import { toastWithUndo } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { JsonBlock } from "@/components/ui/json";
import { LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { ItemLink, When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { sayCount, sayDateAndHour } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { linkTo, toRun } from "../routes";
import { whyNot } from "../words";
import { EditMemory } from "./EditMemory";
import { sizeOf } from "./memory";

const TITLE = "Memory between runs";

type Uses = { reads_state?: boolean; saves_state?: boolean };

function sayUse({ reads_state: reads, saves_state: saves }: Uses): string {
  if (reads && saves) return "Each run reads it at its start. It saves the memory when it ends without an error, or when the code saves it. The next run continues from there.";
  return reads ? "The code reads it. It does not save it at the end of a run." : "The code saves it and never reads it.";
}

/** Who wrote it last, how often, and how large it is. */
function Written({ one, memory: m, nameOf }: { one: One; memory: Memory; nameOf: (email: string) => string }) {
  const values = Object.keys(m.state).length;
  const run = m.run_id && toRun(one.id, m.run_id, one.base);
  const times = m.revision === 1 ? "once" : `${sayCount(m.revision)} times`;
  return (
    <p className="text-xs text-muted-foreground">
      {run ? <>Saved by <ItemLink name={m.updated_at ? `the run of ${sayDateAndHour(new Date(m.updated_at))}` : "a run"} href={linkTo(run)} onOpen={() => one.go(run)} /></> : <>{m.updated_by ? nameOf(m.updated_by) : "Someone"} {values ? "changed" : "cleared"} it {m.updated_at && <When at={m.updated_at} />}</>}. Written {times} so far{values > 0 && `, ${formatBytes(sizeOf(m.state))} of 64 KB`}.
    </p>
  );
}

type Asked = "edit" | "clear" | "back" | null;

const RUNS_NOW = "It is running now. If that run saves its memory at the end, it fails. The files that it wrote are kept.";

/** Clearing it, and putting back what was there before the last change by hand. */
function Question({ one: { id, row }, memory: m, asked, onClose }: { one: One; memory: Memory; asked: Asked; onClose: () => void }) {
  const qc = useQueryClient();
  const after = () => void again(qc, memoryKey(id));
  const act = async (work: () => Promise<Memory>, did: string, failed: string) => {
    const saved = await work().catch((err: unknown) => {
      throw new Error(`${failed} ${whyNot(err)}`);
    });
    onClose();
    after();
    toastWithUndo(did, () => saveMemory(id, m.state, saved.revision), after);
  };
  const running = row.state === "running" && <p>{RUNS_NOW}</p>;
  if (asked === "clear") {
    return <ConfirmDialog open onOpenChange={onClose} title="Clear the memory?" confirmLabel="Clear" busyLabel="Clearing…" destructive description={<div className="grid gap-2"><p>The next run starts from the beginning, as if it had never run.</p>{running}<p>You can restore the current memory until it is changed again.</p></div>} onConfirm={() => act(() => clearMemory(id), "The memory is empty", "It was not cleared.")} />;
  }
  const old = m.replaced!;
  return <ConfirmDialog open onOpenChange={onClose} title="Restore the previous memory?" confirmLabel="Restore" busyLabel="Restoring…" description={<div className="grid gap-2"><p>The next run then goes on from {sayDateAndHour(new Date(old.at))}. What the runs since then did may be done again.</p>{running}</div>} onConfirm={() => act(() => saveMemory(id, old.state, m.revision), "The previous memory was restored", "The memory was not restored.")} />;
}

function Before({ memory: { replaced }, nameOf, onBack }: { memory: Memory; nameOf: (email: string) => string; onBack: () => void }) {
  const [open, setOpen] = useState(false);
  if (!replaced) return null;
  const who = nameOf(replaced.by);
  return (
    <div className="grid justify-items-start gap-2">
      <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>Previous memory {who === "You" ? "you" : who} changed it</Button>
      {open && <><div className="w-full"><JsonBlock title="Before" value={replaced.state} /></div><Button type="button" variant="outline" onClick={onBack}>Restore…</Button></>}
    </div>
  );
}

/** What it is for, and what is in it when that is nothing. */
function About({ memory: m, uses, values }: { memory: Memory; uses: Uses; values: number }) {
  const used = uses.reads_state || uses.saves_state;
  return (
    <>
      {used ? <p className="text-muted-foreground">{sayUse(uses)}</p> : <Note title="The code no longer uses it">An older version did. You can clear it.</Note>}
      {m.revision === 0 && <p>Nothing is saved yet.{uses.saves_state && " The memory is saved after the first successful run."}</p>}
      {m.revision > 0 && values === 0 && <p><b className="font-semibold">It is empty.</b> The next run starts from the beginning.</p>}
    </>
  );
}

function Held({ one, memory: m, uses }: { one: One; memory: Memory; uses: Uses }) {
  const [asked, setAsked] = useState<Asked>(null);
  const close = () => setAsked(null);
  const nameOf = usePeople([m.updated_by, m.replaced?.by]);
  const values = Object.keys(m.state).length;
  return (
    <>
      <DocumentCard title={TITLE}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
          <About memory={m} uses={uses} values={values} />
          {m.revision > 0 && <Written one={one} memory={m} nameOf={nameOf} />}
          {one.row.state === "running" && <Note title="It is running now">That run has read the memory already. A change that you make now is for the next run. If this run saves its memory after your change, it fails. The files that it wrote are kept.</Note>}
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" onClick={() => setAsked("edit")}>{values ? "Edit…" : "Fill in…"}</Button>
            {values > 0 && <Button type="button" variant="outline" onClick={() => setAsked("clear")}>Clear…</Button>}
          </div>
          <Before memory={m} nameOf={nameOf} onBack={() => setAsked("back")} />
        </div>
      </DocumentCard>
      {values > 0 && <JsonBlock title="Memory" value={m.state} />}
      {asked === "edit" ? <EditMemory one={one} memory={m} onClose={close} /> : asked && <Question one={one} memory={m} asked={asked} onClose={close} />}
    </>
  );
}

/** What the automation remembers from one run to the next. Nothing where the code keeps none. */
export function MemoryCard({ one }: { one: One }) {
  const { data, isError, refetch } = useMemory(one.id);
  const uses = one.full.contract.state ?? {};
  if (isError && !data) return <DocumentCard title={TITLE}><NotLoaded small what="The memory" still="It is not affected." onRetry={() => void refetch()} /></DocumentCard>;
  if (!data) return <DocumentCard title={TITLE}><LoadingRows rows={3} /></DocumentCard>;
  return <Held one={one} memory={data} uses={uses} />;
}

/** Whether there is anything to say about it. */
export const keepsMemory = ({ full: { contract: { state } } }: One): boolean => Boolean(state?.reads_state || state?.saves_state || state?.revision);
