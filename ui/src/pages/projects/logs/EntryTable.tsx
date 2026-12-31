import { useState, type ReactNode } from "react";
import { Bot, Lock, Pencil, Trash2 } from "lucide-react";

import { toastWithUndo, undoChange } from "@/api/changes";
import { useEntryChanges, type LogEntry } from "@/api/portal/hooks/logs";
import { nameOf, isMine } from "@/components/logs/logWords";
import { IconButton } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { inApp } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { toast } from "@/lib/toast";
import { LinkTo } from "../parts";
import type { Navigate } from "../words";
import { useMe } from "../work/usePeople";
import { capital, nearDay } from "../work/workWords";
import { LogSheet } from "./LogSheet";

export type EntryColumn = "day" | "person" | "log" | "on";

interface Props {
  entries: LogEntry[];
  /** What is shown beside the entry itself. */
  columns: EntryColumn[];
  /** The entries are all of one logbook, whose fields each have a column where there is room (#3736). */
  fields?: EntryField[];
  onNavigate: Navigate;
}

export interface EntryField {
  key: string;
  label: string;
  /** Figures stand under each other at the right. */
  number: boolean;
}

/** More columns than this do not fit beside the day, the person and the note. */
const MOST_COLUMNS = 5;

const HEADS: Record<EntryColumn, string> = { day: "Day", person: "Person", log: "Logbook", on: "On" };

/** Entries as rows, or as a list on a phone, each with what changes it where the reader may (#3712). */
export function EntryTable({ entries, columns, fields = [], onNavigate }: Props) {
  const [changed, setChanged] = useState<LogEntry | null>(null);
  const { remove, reread } = useEntryChanges();
  const phone = useIsMobile();
  const apart = fields.length > 0 && fields.length <= MOST_COLUMNS;
  const noted = apart && entries.some((e) => e.note);
  const shows = (c: EntryColumn) => columns.includes(c);
  const mayChange = entries.some((e) => e.can_change || e.closed);
  const drop = (e: LogEntry) => remove.mutate(e.id, {
    onSuccess: ({ undo }) => toastWithUndo("Entry deleted", undo && (() => undoChange(undo)), reread, "Entry restored"),
    onError: (error) => toast({ text: `The entry could not be deleted. ${error.message}` }),
  });
  const acts = (e: LogEntry) => e.closed ? <Closed /> : e.can_change && <Acts onChange={() => setChanged(e)} onDelete={() => drop(e)} busy={remove.isPending} />;
  const change = changed && <LogSheet start={{ entry: changed }} project={changed.on.project.id} onClose={() => setChanged(null)} />;
  if (phone) return <><EntryList {...{ entries, columns, onNavigate, acts }} />{change}</>;
  return (
    <>
      <Table>
        <TableHeader>
          <TableRow>
            {columns.filter((c) => c !== "on").map((c) => <TableHead key={c}>{HEADS[c]}</TableHead>)}
            {apart ? fields.map((f) => <TableHead key={f.key} className={f.number ? "text-right" : ""}>{f.label}</TableHead>) : <TableHead>Entry</TableHead>}
            {noted && <TableHead>Note</TableHead>}
            {shows("on") && <TableHead>{HEADS.on}</TableHead>}
            {mayChange && <TableHead><span className="sr-only">Actions</span></TableHead>}
          </TableRow>
        </TableHeader>
        <TableBody>
          {entries.map((e) => (
            <TableRow key={e.id}>
              {shows("day") && <TableCell className="align-top">{capital(nearDay(e.day))}</TableCell>}
              {shows("person") && <TableCell className="align-top"><By entry={e} /></TableCell>}
              {shows("log") && <TableCell className="align-top">{e.log_label}</TableCell>}
              {apart
                ? fields.map((f) => <TableCell key={f.key} className={cn("align-top wrap-anywhere", f.number ? "text-right tabular-nums" : "whitespace-normal")}><Of entry={e} field={f.key} /></TableCell>)
                : <TableCell className="min-w-44 align-top whitespace-normal wrap-anywhere"><Said entry={e} mine={!shows("person")} /></TableCell>}
              {noted && <TableCell className="w-2/5 min-w-40 align-top whitespace-normal wrap-anywhere">{e.note}</TableCell>}
              {shows("on") && <TableCell className="min-w-40 align-top whitespace-normal wrap-anywhere"><On entry={e} onNavigate={onNavigate} /></TableCell>}
              {mayChange && <TableCell className="w-0 py-0.5 text-right align-top">{acts(e)}</TableCell>}
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {change}
    </>
  );
}

/** The entries on a phone, one under the other. */
function EntryList({ entries, columns, onNavigate, acts }: Props & { acts: (e: LogEntry) => ReactNode }) {
  const shows = (c: EntryColumn) => columns.includes(c);
  return (
    <ul className="divide-y">
      {entries.map((e) => (
        <li key={e.id} className="flex items-start gap-2 py-2">
          <div className="grid min-w-0 flex-1 gap-1 wrap-anywhere">
            <Said entry={e} mine={!shows("person")} />
            {(shows("day") || shows("log")) && <span className="text-xs text-muted-foreground">{[shows("day") && capital(nearDay(e.day)), shows("log") && e.log_label].filter(Boolean).join(" · ")}</span>}
            {shows("person") && <By entry={e} />}
            {shows("on") && <On entry={e} onNavigate={onNavigate} />}
          </div>
          {acts(e)}
        </li>
      ))}
    </ul>
  );
}

/** In place of what changes it: its day is closed (#3737). */
const Closed = () => <span className="inline-flex items-center gap-1 px-2 py-1.5 text-xs text-muted-foreground"><Lock aria-hidden className="size-3.5" />Closed</span>;

const Acts = ({ busy, onChange, onDelete }: { busy: boolean; onChange: () => void; onDelete: () => void }) => (
  <span className="inline-flex">
    <IconButton label="Change this entry" size="icon-sm" onClick={onChange}><Pencil aria-hidden /></IconButton>
    <IconButton label="Delete this entry" size="icon-sm" disabled={busy} onClick={onDelete}><Trash2 aria-hidden /></IconButton>
  </span>
);

const Assistant = ({ text, title }: { text: string; title?: string }) => <span title={title} className="inline-flex items-center gap-1 text-xs text-muted-foreground"><Bot aria-hidden className="size-3.5 shrink-0" />{text}</span>;

/** Whose entry it is, and who recorded it where that was not they themselves. */
function By({ entry: { person, by, by_agent } }: { entry: LogEntry }) {
  const name = nameOf(person);
  const other = isMine(by, person.email) ? "" : `recorded by ${nameOf(by)}`;
  return (
    <span className="grid">
      <span className="inline-flex flex-wrap items-center gap-x-2"><bdi>{name}</bdi>{by_agent && <Assistant text="assistant" title={`Recorded by an assistant for ${nameOf(by)}`} />}</span>
      {other && <span className="text-xs text-muted-foreground">{other}</span>}
    </span>
  );
}

/** One value, under the name of its field. */
function Of({ entry, field }: { entry: LogEntry; field: string }) {
  const v = entry.values.find((x) => x.field === field);
  return v ? <Value text={v.text} link={v.type === "link"} cut /> : null;
}

/** The values, each after the name of its field, and the note under them. */
function Said({ entry: { values, note, by, by_agent, person }, mine }: { entry: LogEntry; /** The reader's own entries, where the person is not shown. */ mine: boolean }) {
  const me = useMe();
  const other = isMine(by, me) || isMine(by, person.email) ? "" : `Recorded by ${nameOf(by)}`;
  return (
    <span className="grid">
      <span className="flex flex-wrap gap-x-3">{values.length > 0 ? values.map((v) => <span key={v.field}><span className="text-muted-foreground">{v.label}: </span><b className="font-medium"><Value text={v.text} link={v.type === "link"} /></b></span>) : <span className="text-muted-foreground">No values</span>}</span>
      {note && <span className="text-muted-foreground">{note}</span>}
      {mine && by_agent && <Assistant text="by your assistant" />}
      {mine && other && <span className="text-xs text-muted-foreground">{other}</span>}
    </span>
  );
}

const Value = ({ text, link, cut = false }: { text: string; link: boolean; /** On one line, in a column. */ cut?: boolean }) => (link && /^https?:\/\//.test(text) ? <a href={text} target="_blank" rel="noopener noreferrer" className={cn("text-link hover:underline", cut ? "block max-w-56 truncate" : "inline-block max-w-full truncate align-bottom")} title={text}>{text}</a> : <>{text}</>);

/** What it is recorded on, with a way there. A project's own entry has only the project. */
function On({ entry: { on }, onNavigate }: { entry: LogEntry; onNavigate: Navigate }) {
  const to = inApp(on.url);
  const title = on.title || on.reference || "Untitled";
  return (
    <span className="grid">
      {to ? <LinkTo to={to} onNavigate={onNavigate} className="text-link">{title}</LinkTo> : title}
      {on.kind !== "project" && <span className="text-xs text-muted-foreground">{[on.reference, on.project.name].filter(Boolean).join(" · ")}</span>}
    </span>
  );
}
