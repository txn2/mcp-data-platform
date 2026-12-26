import { useEffect, useMemo, useRef, useState } from "react";
import { Pencil } from "lucide-react";

import type { Column } from "@/api/portal/catalog";
import type { CatalogTable } from "@/api/portal/hooks/catalogTables";
import { SearchInput } from "@/components/patterns/SearchInput";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button, IconButton } from "@/components/ui/button";
import { readDraft } from "@/lib/drafts";
import { markdownToPlainText } from "@/lib/markdownText";
import { sayCount } from "@/lib/values";
import { short } from "../insights/words";
import type { Navigate } from "../parts/KnowledgeFrame";
import { RefLink } from "../parts/RefLink";
import { Part } from "../parts/ThingPage";
import type { CatalogWriting } from "../parts/useCatalogWriting";
import { ColumnEditor, columnDraft } from "./ColumnEditor";
import { NOTHING } from "./words";

const STEP = 50;
const FIND_OVER = 8;
const LINE = 260;

const described = (c: Column) => Boolean(c.aspects.description);

function holds(column: Column, words: string[], nameOf: (value: string) => string) {
  const { description = "", tags = [], glossary_terms: terms = [] } = column.aspects;
  const text = [column.name, description, ...tags, ...terms.map(nameOf)].join(" ").toLowerCase();
  return words.every((w) => text.includes(w));
}

/** What a column means, in full once it is asked for. */
function Meaning({ name, text }: { name: string; text: string }) {
  const [all, setAll] = useState(false);
  const plain = useMemo(() => markdownToPlainText(text), [text]);
  const cut = [...plain].length > LINE;
  // Marks of Markdown, such as a link or a list, are only seen in full.
  const more = cut || plain.trim() !== text.trim();
  return (
    <>
      {all ? <MarkdownRenderer content={text} bare /> : <p className="wrap-anywhere">{short(plain, LINE)}</p>}
      {(cut || (more && all)) && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} aria-label={all ? undefined : `Show all of it, ${name}`} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </>
  );
}

function Marks({ column, nameOf, onNavigate }: { column: Column; nameOf: (value: string) => string; onNavigate: Navigate }) {
  const { tags = [], glossary_terms: terms = [] } = column.aspects;
  if (tags.length + terms.length === 0) return null;
  return (
    <div className="flex flex-wrap gap-x-3 text-xs">
      {tags.map((t) => <RefLink key={t} reference={`mcp:tag:${t}`} name={t} kind="tag" onNavigate={onNavigate} />)}
      {terms.map((t) => <RefLink key={t} reference={t} name={nameOf(t)} kind="glossary_term" onNavigate={onNavigate} />)}
    </div>
  );
}

interface CardProps {
  table: CatalogTable;
  nameOf: (value: string) => string;
  writing: CatalogWriting;
  /** The column that the address names. */
  at?: string;
  onFull: (column: string) => void;
  onNavigate: Navigate;
}

function ColumnRow({ column, table, nameOf, onDescribe, onNavigate }: Pick<CardProps, "table" | "nameOf" | "onNavigate"> & { column: Column; onDescribe: () => void }) {
  const { description } = column.aspects;
  const kept = table.writable && readDraft(columnDraft(table.reference, column.name)) !== null;
  return (
    <div className="flex items-start gap-2">
      <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-0.5">
        {description ? <Meaning name={column.name} text={description} /> : <p className="text-muted-foreground">{NOTHING}</p>}
        {kept && <p className="text-warn">You have text for it that is not saved. <Button type="button" variant="link" className="px-0" onClick={onDescribe}>Go on writing</Button></p>}
        <Marks column={column} nameOf={nameOf} onNavigate={onNavigate} />
      </div>
      {table.writable && <IconButton data-describe={column.name} label={`Describe ${column.name}`} onClick={onDescribe}><Pencil aria-hidden /></IconButton>}
    </div>
  );
}

/** Which columns are drawn, and which one is written about. */
function useShown({ table, nameOf, at }: Pick<CardProps, "table" | "nameOf" | "at">) {
  const all = useMemo(() => [...table.columns].sort((a, b) => a.ordinal - b.ordinal), [table.columns]);
  const [find, setFind] = useState("");
  const [only, setOnly] = useState(false);
  const [limit, setLimit] = useState(() => Math.max(STEP, all.findIndex((c) => c.name === at) + 1));
  const [editing, setEditing] = useState<string | null>(null);
  // The ones described while only those without are shown stay where they are.
  const [done, setDone] = useState<ReadonlySet<string>>(new Set());
  const words = find.toLowerCase().split(/\s+/).filter(Boolean);
  const found = all.filter((c) => c.name === editing || (holds(c, words, nameOf) && (!only || !described(c) || done.has(c.name))));
  const after = (name: string) => found.slice(found.findIndex((c) => c.name === name) + 1).find((c) => !described(c));
  const edit = (name: string | null) => {
    if (name) setLimit((n) => Math.max(n, found.findIndex((c) => c.name === name) + 1));
    setEditing(name);
  };
  return {
    all, find, only, editing, found, after, edit, limit, setLimit,
    without: all.filter((c) => !described(c)).length,
    setFind: (text: string) => { setFind(text); setLimit(STEP); },
    setOnly: (on: boolean) => { setOnly(on); setDone(new Set()); setLimit(STEP); },
    onDone: (name: string, next: boolean) => {
      setDone((d) => new Set([...d, name]));
      edit(next ? (after(name)?.name ?? null) : null);
    },
  };
}

type Shown = ReturnType<typeof useShown>;

/** How many still need a description, and showing only those. */
function Without({ all, without, only, setOnly }: Shown) {
  if (all.length === 0) return null;
  if (without === 0 && !only) return <span className="font-normal text-muted-foreground">All have a description</span>;
  if (without === all.length) return <span className="font-normal text-muted-foreground">None has a description yet</span>;
  return <Button type="button" variant="outline" aria-pressed={only} className="aria-pressed:bg-selected aria-pressed:text-link" onClick={() => setOnly(!only)}>Without a description{without > 0 && ` ${sayCount(without)}`}</Button>;
}

function None({ all, find, only, setFind, setOnly }: Shown) {
  if (all.length === 0) return <p className="text-muted-foreground">The connection reports no columns for this table.</p>;
  const clear = () => {
    setFind("");
    setOnly(false);
  };
  return <p role="status" className="text-muted-foreground">{only && !find.trim() ? "Every column has a description now." : "No column fits."} <Button type="button" variant="link" className="px-0" onClick={clear}>Show all columns</Button></p>;
}

/** After writing, the cursor goes back to the pencil of the column. */
function useBackToPencil(box: React.RefObject<HTMLElement | null>, editing: string | null) {
  const last = useRef<string | null>(null);
  useEffect(() => {
    if (!editing && last.current) box.current?.querySelector<HTMLElement>(`[data-describe="${CSS.escape(last.current)}"]`)?.focus();
    last.current = editing;
  }, [editing, box]);
}

/** The columns of a table: what each one means, written where it is read. */
export function ColumnsCard({ table, nameOf, writing, at, onFull, onNavigate }: CardProps) {
  const shown = useShown({ table, nameOf, at });
  const { all, find, setFind, editing, edit, found, limit, setLimit, after, onDone } = shown;
  const box = useRef<HTMLUListElement>(null);
  useBackToPencil(box, editing);
  useEffect(() => {
    if (at) box.current?.querySelector(`[data-column="${CSS.escape(at)}"]`)?.scrollIntoView?.({ block: "center" });
  }, [at]);
  return (
    <Part title={<span className="flex min-h-control flex-wrap items-center justify-between gap-2"><span>Columns <span className="font-normal text-muted-foreground">{sayCount(all.length)}</span></span><Without {...shown} /></span>}>
      {all.length > FIND_OVER && <SearchInput aria-label="Find a column" placeholder="Find a column" value={find} onChange={(e) => setFind(e.target.value)} />}
      {found.length === 0 && <None {...shown} />}
      <ul ref={box} className="grid grid-cols-[minmax(0,1fr)]">
        {found.slice(0, limit).map((c) => (
          <li key={c.name} data-column={c.name} aria-current={c.name === at || undefined} className="grid grid-cols-[minmax(0,1fr)] gap-x-4 gap-y-1 border-t py-2.5 aria-[current]:bg-selected md:grid-cols-[minmax(0,14rem)_minmax(0,1fr)]">
            <div className="grid content-start font-mono text-code wrap-anywhere"><b>{c.name}</b><span className="text-muted-foreground">{c.data_type}</span></div>
            {editing === c.name
              ? <ColumnEditor table={table} column={c} writing={writing} hasNext={after(c.name) !== undefined} onDone={(next) => onDone(c.name, next)} onFull={() => onFull(c.name)} />
              : <ColumnRow table={table} column={c} nameOf={nameOf} onDescribe={() => edit(c.name)} onNavigate={onNavigate} />}
          </li>
        ))}
      </ul>
      {found.length > limit && (
        <div className="flex items-center gap-3">
          <Button type="button" variant="outline" onClick={() => setLimit(limit + STEP)}>Show {Math.min(STEP, found.length - limit)} more</Button>
          <span role="status" className="text-muted-foreground">{sayCount(limit)} of {sayCount(found.length)}</span>
        </div>
      )}
    </Part>
  );
}
