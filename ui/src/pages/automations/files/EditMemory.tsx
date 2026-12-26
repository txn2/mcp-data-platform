import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { memoryKey, readMemory, saveMemory, type Memory, type MemoryValues } from "@/api/automations/files";
import { again } from "@/api/automations/keys";
import { useWork } from "@/api/automations/one";
import { changedSince, toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { formatBytes } from "@/lib/format";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import type { One } from "../page/useOne";
import { titleOf, whyNot } from "../words";
import { differences, rowsOf, sizeOf, tooLarge, valuesOf, wrongText } from "./memory";
import { ValueFields } from "./ValueFields";

type How = "list" | "text";
const HOW = [{ value: "list" as How, label: "One by one" }, { value: "text" as How, label: "As text" }];
const FEW = 6;

const same = (a: MemoryValues, b: MemoryValues) => JSON.stringify(a) === JSON.stringify(b);
const textOf = (values: MemoryValues) => JSON.stringify(values, null, 2);

function useDraft(start: MemoryValues) {
  const [how, setHow] = useState<How>("list");
  const [rows, setRows] = useState(() => rowsOf(start));
  const [text, setText] = useState(() => textOf(start));
  const [stuck, setStuck] = useState(false);
  const values = how === "list" ? valuesOf(rows) : wrongText(text) ? null : (JSON.parse(text) as MemoryValues);
  const turn = (to: How) => {
    // What is wrong has to be put right first: the other view could not show it.
    setStuck(!values);
    if (!values) return;
    if (to === "text") setText(textOf(values));
    else setRows(rowsOf(values));
    setHow(to);
  };
  return { how, turn, rows, setRows, text, setText, values, stuck: stuck && !values };
}

/** A run saved while it was being edited: both, and which one to keep. */
function Clash({ theirs, mine, busy, onMine, onTheirs }: { theirs: MemoryValues; mine: MemoryValues; busy: boolean; onMine: () => void; onTheirs: () => void }) {
  const list = differences(theirs, mine);
  return (
    <Note tone="warn" title="The memory was saved while you were editing">
      <p>Yours is not saved yet.</p>
      <dl className="my-2 grid gap-2">
        {list.slice(0, FEW).map((d) => (
          <div key={d.name}>
            <dt className="font-mono text-code wrap-anywhere">{d.name}</dt>
            <dd className="line-clamp-3 wrap-anywhere"><span className="text-muted-foreground">Saved now:</span> {d.theirs}</dd>
            <dd className="line-clamp-3 wrap-anywhere"><span className="text-muted-foreground">Yours:</span> {d.mine}</dd>
          </div>
        ))}
      </dl>
      {list.length > FEW && <p>And {list.length - FEW} more.</p>}
      <div className="mt-2 flex flex-wrap gap-2">
        <Button type="button" busy={busy && "Saving…"} onClick={onMine}>Save mine</Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onTheirs}>Keep what is saved now</Button>
      </div>
    </Note>
  );
}

const RUNNING = "That run has read the memory already. If it saves its memory at the end, it fails, because you changed it in between. The files that it wrote stay.";

function useSaving({ one: { id }, memory, onClose }: Props, values: MemoryValues | null) {
  const qc = useQueryClient();
  const work = useWork();
  const [now, setNow] = useState<Memory | null>(null);
  const after = () => void again(qc, memoryKey(id));
  const send = (over: Memory) => {
    if (!values || tooLarge(values)) return;
    if (same(values, over.state)) {
      onClose();
      return toast({ text: "Nothing was changed" });
    }
    work.mutate(async () => {
      const saved = await saveMemory(id, values, over.revision).catch(async (err: unknown) => {
        // The one that is there now is shown beside what was typed.
        if (changedSince(err)) setNow(await readMemory(id));
        throw err;
      });
      onClose();
      toastWithUndo(Object.keys(values).length > 0 ? "Saved. The next run reads it" : "The memory is empty. The next run starts from the beginning", () => saveMemory(id, over.state, saved.revision), after);
    });
  };
  const keepTheirs = () => {
    after();
    onClose();
    toast({ text: "The memory was not changed" });
  };
  return { work, now, send: () => send(now ?? memory), keepTheirs };
}

interface Props {
  one: One;
  memory: Memory;
  onClose: () => void;
}

/** How large it is, or by how much it is too large. The text says the second itself. */
function Size({ how, values }: { how: How; values: MemoryValues | null }) {
  if (!values) return null;
  const over = tooLarge(values);
  if (over) return how === "list" && <Note tone="error" title="It is too large">{over}</Note>;
  return <p className="text-xs text-muted-foreground">{plural(Object.keys(values).length, "value")}, {formatBytes(sizeOf(values))} of 64 KB</p>;
}

function Fields({ draft }: { draft: ReturnType<typeof useDraft> }) {
  const { how, values } = draft;
  return (
    <>
      <SegmentField label="How to edit it" options={HOW} value={how} onChange={draft.turn} error={draft.stuck ? "Put right what is marked first." : undefined} />
      {how === "list" ? <ValueFields rows={draft.rows} onChange={draft.setRows} onText={() => draft.turn("text")} /> : (
        <TextAreaField label="Memory" code required rows={16} help="Names and values between { and }. The next run reads exactly this." value={draft.text} onChange={draft.setText} check={wrongText} missing="Type at least { and }." />
      )}
      <Size how={how} values={values} />
    </>
  );
}

/** Changes what the automation remembers, value by value or as text. */
export function EditMemory(props: Props) {
  const { one: { row }, memory, onClose } = props;
  const draft = useDraft(memory.state);
  const { values } = draft;
  const { work, now, send, keepTheirs } = useSaving(props, values);
  const busy = work.isPending;
  return (
    <Sheet
      open
      kind="side"
      title="Edit the memory"
      about={titleOf(row)}
      dirty={!values || !same(values, memory.state)}
      busy={busy}
      onClose={onClose}
      onSubmit={send}
      failure={work.isError && !now && <Note tone="error" title="It was not saved">{whyNot(work.error)} Your values are still here.</Note>}
      footer={!now && <><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>Save</Button></>}
    >
      {row.state === "running" && !now && <Note tone="warn" title="It is running now">{RUNNING}</Note>}
      {now && values && <Clash theirs={now.state} mine={values} busy={busy} onMine={send} onTheirs={keepTheirs} />}
      <Fields draft={draft} />
    </Sheet>
  );
}
