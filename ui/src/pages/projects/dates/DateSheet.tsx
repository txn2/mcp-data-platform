import { useMemo, useState } from "react";
import { FileText, Layers, SquareCheck } from "lucide-react";

import { changedSince, latestVersion, toastWithUndo, undoChange } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import { useDatesRefresh, useProjectDates, useRemoveDate, useSaveDate, type DateInput, type ProjectDate } from "@/api/portal/hooks/projectDates";
import { useBoard } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { SheetButtons } from "../parts";
import { sayDay, short } from "../work/workWords";
import { NAME_MAX, NOTE_MAX, sayDates } from "./dateWords";

const ICONS = { epic: Layers, work_item: SquareCheck, page: FileText };
const linkId = (l: ProjectDate["link"]) => (l ? `${l.kind}:${l.id}` : null);
const linkItem = (l: NonNullable<ProjectDate["link"]>): PickItem => ({ id: linkId(l)!, name: l.title, detail: l.reference, icon: ICONS[l.kind] });

/** The epics and open work items a date can be about. */
function useLinks(project: string): { source: PickSource; known: PickItem[] } {
  const { data, isError, refetch } = useBoard(project);
  return useMemo(() => {
    const known = [
      ...(data?.epics ?? []).map((e): PickItem => ({ id: `epic:${e.id}`, name: e.title, detail: `Epic ${e.reference}`, icon: Layers })),
      ...(data?.items ?? []).filter((x) => x.state !== "closed").map((x): PickItem => ({ id: `work_item:${x.id}`, name: x.title, detail: x.reference, icon: SquareCheck })),
    ];
    return { known, source: { word: ["epic or work item", "epics and work items"], placeholder: "Search epics and work items", items: known, loading: !data && !isError, failed: isError, onRetry: () => void refetch() } };
  }, [data, isError, refetch]);
}

interface Written {
  name: string;
  kind: "day" | "range";
  first: string;
  last: string;
  note: string;
  link: string | null;
}
const EMPTY: Written = { name: "", kind: "day", first: "", last: "", note: "", link: null };
const written = ({ name, first, last = "", note = "", link }: ProjectDate): Written => ({ name, kind: last ? "range" : "day", first, last, note, link: linkId(link) });
const sent = (d: Written, was?: ProjectDate): DateInput => ({
  name: d.name.trim(), first: d.first, last: d.kind === "range" ? d.last : "", note: d.note.trim(), link: d.link ?? "", ...(was && { base_version: was.version }),
});
/** What the reader changed from `was`, and theirs for the rest. */
const withMine = (mine: Written, was: Written, theirs: Written): Written =>
  Object.fromEntries((Object.keys(theirs) as (keyof Written)[]).map((k) => [k, mine[k] === was[k] ? theirs[k] : mine[k]])) as unknown as Written;
const ADD = { title: "New date", save: "Add date", done: "added", undone: "Date removed" };
const CHANGE = { title: "Change date", save: "Save", done: "changed", undone: "Date restored" };

/** Adds a date to a project, or changes one (#3592). */
export function DateSheet({ project, date: opened, start, onClose }: { project: string; date?: ProjectDate; /** The day it starts with. */ start?: string; onClose: () => void }) {
  // What is under the reader's own changes: the date as it was opened, or as somebody else saved it since.
  const [was, setWas] = useState(opened);
  const [first, setFirst] = useState<Written>(() => (opened ? written(opened) : { ...EMPTY, first: start ?? "" }));
  const [d, setD] = useState(first);
  const put = (more: Partial<typeof d>) => setD((x) => ({ ...x, ...more }));
  const save = useSaveDate(project);
  const remove = useRemoveDate(project);
  const refresh = useDatesRefresh();
  const { refetch } = useProjectDates(project, false);
  const { source, known } = useLinks(project);
  const words = was ? CHANGE : ADD;
  const busy = save.isPending || remove.isPending;

  /** Goes on from what somebody else saved: the reader's own changes stay, and the next save replaces theirs. */
  const goOn = async () => {
    const now = (await refetch()).data?.dates.find((x) => x.id === was?.id);
    if (!now) return;
    const theirs = written(now);
    setWas(now);
    setFirst(theirs);
    setD((mine) => withMine(mine, first, theirs));
  };
  const send = () => save.mutate({ id: was?.id, input: sent(d, was) }, {
    onSuccess: (now) => {
      onClose();
      toastWithUndo(`“${short(now.name, 40)}” ${words.done}: ${sayDates(now)}`, now.undo && (() => undoChange(now.undo!)), () => void refresh(), words.undone);
    },
    onError: (e) => changedSince(e) && void goOn(),
  });
  const drop = () => remove.mutate(was!.id, {
    onSuccess: ({ undo }) => {
      onClose();
      toastWithUndo(`“${short(was!.name, 40)}” deleted`, undo && (() => undoChange(undo)), () => void refresh(), "Date restored");
    },
  });

  return (
    <Sheet
      open
      onClose={onClose}
      title={words.title}
      dirty={(Object.keys(first) as (keyof Written)[]).some((k) => d[k] !== first[k])}
      busy={busy}
      onSubmit={send}
      failure={(save.error ?? remove.error) && <NotDone save={save.error} remove={remove.error} read={was?.version} />}
      footer={<>{was && <Button type="button" variant="ghost" className="mr-auto text-destructive" disabled={busy} busy={remove.isPending && "Deleting…"} onClick={drop}>Delete</Button>}<SheetButtons busy={save.isPending} onClose={onClose}>{words.save}</SheetButtons></>}
    >
      <TextField label="Name" required missing="Enter a name, such as “Opening day”." max={NAME_MAX} example="Opening day" value={d.name} onChange={(name) => put({ name })} />
      <SegmentField label="Length" value={d.kind} onChange={(kind) => put({ kind })} options={[{ value: "day", label: "One day" }, { value: "range", label: "Several days" }]} />
      <Days value={d} onChange={put} />
      <PickOneField label="Related to" empty="Nothing" help="An epic or a work item." source={source} known={was?.link ? [linkItem(was.link), ...known] : known} value={d.link} onChange={(link) => put({ link })} />
      <TextAreaField label="Note" max={NOTE_MAX} value={d.note} onChange={(note) => put({ note })} />
    </Sheet>
  );
}

function NotDone({ save, remove, read }: { save: Error | null; remove: Error | null; /** The version the form goes on from. */ read?: number }) {
  if (changedSince(save)) return <Newer error={save!} read={read} />;
  const failure = save ?? remove;
  return failure && <Note tone="error" title={`The date could not be ${save ? "saved" : "deleted"}`}>{failure.message}</Note>;
}

/** Somebody else saved the date while the form was open. */
function Newer({ error, read = 0 }: { error: Error; read?: number }) {
  const by = changedSince(error)?.by;
  const name = useName(by) || by || "Someone else";
  return <Note tone="warn" title="This date was changed">{name} changed this date while you were editing. Your changes are kept.{read >= Number(latestVersion(error)) && " The other fields show what is saved now. Save again to overwrite their change."}</Note>;
}

/** The day, or the first and the last. */
function Days({ value: { kind, first, last }, onChange }: { value: Written; onChange: (more: Partial<Written>) => void }) {
  const range = kind === "range";
  return (
    <div className="grid gap-4 md:grid-cols-2">
      <DateField label={range ? "First day" : "Date"} required value={first} onChange={(v) => onChange({ first: v })} />
      {range && <DateField label="Last day" required value={last} onChange={(v) => onChange({ last: v })} check={(v) => (first && v < first ? `The last day is before the first day, ${sayDay(first)}.` : "")} />}
    </div>
  );
}
