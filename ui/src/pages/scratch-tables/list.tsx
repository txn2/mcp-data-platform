import { Code, Copy, ExternalLink, RefreshCw, Trash2 } from "lucide-react";

import type { ScratchRow } from "@/api/tables/scratch";
import { Person } from "@/components/patterns/Person";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { Status } from "@/components/ui/status";
import { Count, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { sayCount, sayWhen } from "@/lib/values";
import type { Keeping } from "./useKeeping";
import { FROM, isNotMade, pageOf, queryFor, sourcePage, STATES, whyNot, type Navigate } from "./words";

const Under = ({ children }: { children: string }) => <span className="block truncate text-xs text-muted-foreground" title={children}>{children}</span>;

function StateCell({ row }: { row: ScratchRow }) {
  const { word, tone, more } = STATES[row.state];
  const says = more?.(row);
  return <><Status word={word} tone={tone} />{says && <Under>{says}</Under>}</>;
}

export const COLUMNS: ListColumn<ScratchRow>[] = [
  { id: "file", label: "Made from", text: (r) => r.source.name, cell: (r) => <><span className="block truncate" title={r.source.name}>{r.source.name}</span><Under>{FROM[r.source.kind].word}</Under></>, width: 180, order: "text" },
  { id: "state", label: "State", text: (r) => STATES[r.state].word, cell: (r) => <StateCell row={r} />, width: 180, order: "text" },
  { id: "connection", label: "Connection", text: (r) => r.connection, width: 120, order: "text" },
  { id: "columns", label: "Columns", text: (r) => (r.columns ? sayCount(r.columns) : "–"), cell: (r) => (r.columns ? <Count n={r.columns} /> : "–"), width: 90, order: "amount", number: true },
  { id: "made_by", label: "Made by", text: (r) => r.made_by, cell: (r) => <Person email={r.made_by} />, width: 140, order: "text" },
  { id: "made", label: "Made", text: (r) => sayWhen(new Date(r.made_at)), cell: (r) => <When at={r.made_at} />, width: 110, order: "time" },
];

export const copyName = (row: ScratchRow) => copyText(row.full_name, "The name", `“${row.full_name}” is copied`);

/** What brings a table up to date, when it is not. */
function updating(row: ScratchRow, keep: Keeping): Action[] {
  const reason = whyNot(row) ?? (keep.busy === row.id ? "It is being done now" : undefined);
  if (row.state === "older") return [{ id: "update", label: `Update to version ${sayCount(row.newest_version)}`, icon: RefreshCw, reason, onSelect: () => keep.update(row) }];
  if (row.state === "failed") return [{ id: "update", label: "Try again", icon: RefreshCw, reason, onSelect: () => keep.update(row) }];
  if (row.state !== "stuck") return [];
  if (row.may_correct) return [{ id: "correct", label: "Correct the file and update…", icon: RefreshCw, reason, hint: row.reason, onSelect: () => keep.correct(row) }];
  return [{ id: "update", label: "Try again", icon: RefreshCw, reason, hint: row.reason, onSelect: () => keep.update(row) }];
}

export function openSource(row: ScratchRow, admin: boolean, go: Navigate): Action[] {
  const page = sourcePage(row, admin);
  const hook = row.source.kind === "webhook";
  if (!page && !row.source.missing) return [];
  return [{ id: "source", label: hook ? "Open the webhook" : "Open the file", icon: ExternalLink, reason: page ? undefined : `The ${hook ? "webhook" : "file"} was deleted`, onSelect: () => page && go(page) }];
}

export const rowOf = (go: Navigate, keep: Keeping, admin: boolean) => (r: ScratchRow): ListRow => {
  const { word, tone, more } = STATES[r.state];
  const says = more?.(r);
  return {
    id: r.id,
    name: r.name,
    href: inBase(pageOf(r.id)),
    onOpen: () => go(pageOf(r.id)),
    line: [<Status key="state" word={word} tone={tone} />, ...(says ? [says] : []), r.source.name],
    direct: { id: "copy", label: "Copy the full name", icon: Copy, onSelect: () => copyName(r) },
    actions: [
      [
        { id: "query", label: "Copy a query for it", icon: Code, reason: isNotMade(r) ? "The table does not exist yet" : undefined, onSelect: () => copyText(queryFor(r), "The query") },
        ...openSource(r, admin, go),
        ...updating(r, keep),
      ],
    ],
    destructive: [{ id: "remove", label: "Remove…", icon: Trash2, reason: whyNot(r), onSelect: () => keep.remove(r) }],
  };
};

const word = <T extends object>(from: T) => (value: string) => (from as Record<string, { word: string } | undefined>)[value]?.word;
const ORDER = Object.keys(STATES);

type Choices = (name: string, label?: (value: string) => string | undefined) => { value: string; label?: string; count?: number }[];

export const filtersOf = ({ choices }: { choices: Choices }): ListFilter[] => [
  { id: "state", label: "State", options: [...choices("state", word(STATES))].sort((a, b) => ORDER.indexOf(a.value) - ORDER.indexOf(b.value)) },
  { id: "from", label: "Made from", options: choices("from", word(FROM)) },
  { id: "connection", label: "Connection", options: choices("connection") },
  { id: "made_by", label: "Made by", options: choices("made_by") },
];
