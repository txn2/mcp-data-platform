import { useState } from "react";
import { BookOpen, Lightbulb } from "lucide-react";

import { changedSince } from "@/api/changes";
import { findReplacement, findTables, useCorrectInsight, useInsight, type Insight, type InsightDetail, type InsightKind } from "@/api/portal/hooks/insights";
import { RadioField } from "@/components/ui/choice-field";
import { Button } from "@/components/ui/button";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { FormButtons, messageOf, useSending } from "../parts/sending";
import { NewerNote } from "./Newer";
import { Wrote } from "./Wrote";
import { KINDS, short } from "./words";

export const NOTE_MAX = 2000;
const TEXT_MIN = 10;
const TEXT_MAX = 4000;
const TABLES_MAX = 10;

/** The reason for a no: for one insight, or the same for several. */
export function DeclineForm({ insight, newer, count = 1, onSend, onClose }: { insight?: Insight; newer?: InsightDetail; count?: number; onSend: (note: string) => Promise<void>; onClose: () => void }) {
  const [note, setNote] = useState("");
  const { busy, failure, submit } = useSending(() => onSend(note.trim()), insight ? "It was not declined" : "They were not declined");
  useUnsavedChangesGuard(note.trim() !== "");
  return (
    <Sheet
      open
      kind="small"
      onClose={onClose}
      title={insight ? "Reason for declining" : `Decline ${plural(count, "insight")}?`}
      about={insight ? short(insight.name, 110) : "The same reason is used for all of them."}
      dirty={note.trim() !== ""}
      busy={busy}
      failure={failure}
      onSubmit={submit}
      footer={<FormButtons busy={busy} label="Decline" doing="Declining…" onCancel={onClose} failed={failure !== null} />}
    >
      {newer && <NewerNote insight={newer} />}
      <TextAreaField
        label="Reason"
        required
        value={note}
        onChange={setNote}
        max={NOTE_MAX}
        missing="Say why. The person who found it reads this."
        help={insight ? "The person who reported the insight sees this reason. They can correct the insight and submit it again." : "The people who reported these insights see this reason."}
      />
    </Sheet>
  );
}

const PICTURES: Record<string, PickItem["icon"]> = { "Knowledge pages": BookOpen, Insights: Lightbulb };

const replacements = (not: string): PickSource => ({
  word: ["page or insight", "pages and insights"],
  placeholder: "Search pages and insights",
  search: async (text, signal) => {
    const { items } = await findReplacement(not, text, signal);
    return { items: items.map((i) => ({ ...i, icon: PICTURES[i.group ?? ""] })) };
  },
});

/** Says that something else took its place. */
export function OutdatedForm({ insight, newer, onSend, onClose }: { insight: Insight; newer?: InsightDetail; onSend: (body: { note: string; replaced_by?: string }) => Promise<void>; onClose: () => void }) {
  const applied = insight.status === "applied";
  const [other, setOther] = useState<string | null>(null);
  const [source] = useState(() => replacements(insight.id));
  const [note, setNote] = useState("");
  const dirty = other !== null || note.trim() !== "";
  const { busy, failure, submit } = useSending(() => onSend({ note: note.trim(), replaced_by: other ?? undefined }), "It was not saved");
  useUnsavedChangesGuard(dirty);
  return (
    <Sheet
      open
      kind="small"
      onClose={onClose}
      title={applied ? "What says it now?" : "What says it already?"}
      about={short(insight.name, 110)}
      dirty={dirty}
      busy={busy}
      failure={failure}
      onSubmit={submit}
      footer={<FormButtons busy={busy} label="Mark as outdated" doing="Saving…" onCancel={onClose} failed={failure !== null} />}
    >
      {newer && <NewerNote insight={newer} />}
      <p>{applied ? "It no longer appears in search. The page or catalog entry keeps the text that was added from it." : "The insight is removed from the list and from search."}</p>
      <PickOneField label="A page or another insight" help="Optional. Leave this empty if nothing replaces it." source={source} value={other} onChange={(id) => setOther(id)} />
      <TextAreaField label="Note" rows={2} value={note} onChange={setNote} max={NOTE_MAX} />
    </Sheet>
  );
}

const TABLES: PickSource = { word: ["table", "tables"], placeholder: "Search tables", search: findTables };

const sameTables = (a: string[], b: string[]) => a.length === b.length && a.every((t) => b.includes(t));

function checkText(insight: InsightDetail, kind: InsightKind, tables: string[]) {
  return (text: string) => {
    if ([...text.trim()].length < TEXT_MIN) return `Write at least ${TEXT_MIN} characters, so that others understand it later.`;
    const same = insight.status === "declined" && text.trim() === insight.text.trim() && kind === insight.kind && sameTables(tables, insight.tables.map((t) => t.reference));
    return same ? "Nothing is different from what was declined. Change what the reviewer asked for." : "";
  };
}

function CorrectFields({ insight, onSaved, onClose }: { insight: InsightDetail; onSaved: (saved: InsightDetail) => void; onClose: () => void }) {
  const again = insight.status === "declined";
  const correct = useCorrectInsight();
  const [text, setText] = useState(insight.text);
  const [kind, setKind] = useState(insight.kind);
  const [tables, setTables] = useState(() => insight.tables.map((t) => t.reference));
  const dirty = text !== insight.text || kind !== insight.kind || !sameTables(tables, insight.tables.map((t) => t.reference));
  const { busy, failure, submit } = useSending(async () => {
    onSaved(await correct.mutateAsync({ insight, text: text.trim(), kind, tables }));
  }, "It was not saved", (error) => (changedSince(error) ? "A reviewer decided about it while you were writing. Copy your text, close this, and look at the decision." : messageOf(error)));
  useUnsavedChangesGuard(dirty);
  return (
    <Sheet
      open
      onClose={onClose}
      title={again ? "Correct it and send it again" : "Correct this insight"}
      dirty={dirty}
      busy={busy}
      failure={failure}
      onSubmit={submit}
      footer={<FormButtons busy={busy} label={again ? "Send it again" : "Save"} doing={again ? "Sending…" : "Saving…"} onCancel={onClose} failed={failure !== null} />}
    >
      {again && insight.decision?.note && <Wrote by={insight.decision.by} note={insight.decision.note} />}
      <TextAreaField
        label="What is true"
        required
        missing="Write what is true."
        rows={7}
        value={text}
        onChange={setText}
        max={TEXT_MAX}
        check={checkText(insight, kind, tables)}
        help="Write it so a colleague can understand it without more context. Name the table or column."
      />
      <RadioField label="Kind" value={kind} onChange={setKind} options={KINDS} />
      <PickManyField label="Tables it is about" source={TABLES} known={insight.tables.map((t) => ({ id: t.reference, name: t.name }))} value={tables} onChange={(ids) => setTables(ids)} max={TABLES_MAX} />
    </Sheet>
  );
}

/** Corrects an insight that waits, or sends one that was declined again. */
export function CorrectForm({ id, onSaved, onClose }: { id: string; onSaved: (saved: InsightDetail) => void; onClose: () => void }) {
  const { data, isError, refetch } = useInsight(id);
  if (data) return <CorrectFields insight={data} onSaved={onSaved} onClose={onClose} />;
  return (
    <Sheet open onClose={onClose} dirty={false} title="Correct this insight" footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {isError ? <NotLoaded small what="This insight" onRetry={() => void refetch()} /> : <Loading />}
    </Sheet>
  );
}
