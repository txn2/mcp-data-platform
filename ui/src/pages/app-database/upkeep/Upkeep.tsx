import { useEffect, useRef, useState } from "react";
import { CircleX, Table2, TriangleAlert } from "lucide-react";

import { useTables, type TableStats } from "@/api/appdb/health";
import { useStartUpkeep, useUpkeep, type UpkeepDone, type UpkeepRunning } from "@/api/appdb/upkeep";
import { useNames } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { PickOneField } from "@/components/ui/picker";
import { Loading, Note, NotLoaded } from "@/components/ui/say";
import { IN_LINE } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { EMPTY_LIST } from "@/lib/list";
import { toast } from "@/lib/toast";
import { plural, sayDuration } from "@/lib/values";
import { Few } from "@/pages/connections/parts";
import { StopSession } from "../health/Findings";
import { said, shortName, spell, upper } from "../words";
import { actionIn, actionOf, ACTIONS, sayWhy, type Action } from "./actions";

const MOST = 200;
const FEW = 3;

const nameOf = (t: TableStats) => `${t.schema}.${t.name}`;
const detailOf = (t: TableStats) => `${formatBytes(t.size_bytes)}, ${plural(t.row_estimate, "row")}`;

/** The tables to choose from. One of many is found by the server. */
function useChoice(name: string, table: string | null) {
  const [text, setText] = useState("");
  const list = useTables(name, { ...EMPTY_LIST, q: text, sort: { key: "size", dir: "desc" } }, MOST);
  const its = useTables(name, { ...EMPTY_LIST, q: table ? shortName(table).split(".").pop()! : "" }, MOST);
  const one = table ? (list.rows.find((t) => nameOf(t) === table) ?? its.rows.find((t) => nameOf(t) === table)) : undefined;
  const itemOf = (t: TableStats) => ({ id: nameOf(t), name: shortName(nameOf(t)), detail: detailOf(t), icon: Table2 });
  return {
    list, one,
    known: one ? [itemOf(one)] : table ? [{ id: table, name: shortName(table), icon: Table2 }] : [],
    source: {
      word: ["table", "tables"] as [string, string], placeholder: "Search tables", items: list.rows.map(itemOf), total: list.total,
      onSearch: setText, loading: list.load === "loading" || list.load === "searching", failed: list.load === "failed", onRetry: list.onAgain,
    },
  };
}

function Question({ action, table, tables, bytes, onClose, onRun }: { action: Action; table?: TableStats; tables: number; bytes: number; onClose: () => void; onRun: () => void }) {
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={action.locks ? "Shrink this table?" : `${action.label} for the whole database?`}
      description={action.locks ? (
        <div className="grid gap-2">
          {table && <p className="wrap-anywhere"><code className="text-code">{shortName(nameOf(table))}</code>, {formatBytes(table.size_bytes)}</p>}
          <p><b>The table cannot be read or changed until this is complete.</b> For large tables, this can take several minutes. Applications that use the table wait or fail.</p>
          <p>The server needs free disk space of the same size as the table. If the operation is not complete after 10 minutes, it is stopped and the table is not changed.</p>
        </div>
      ) : <p>{plural(tables, "table")}{bytes > 0 && ` with ${formatBytes(bytes)}`}. The tables stay available, but the server load increases. The operation is stopped after 10 minutes.</p>}
      confirmLabel={action.locks ? "Shrink table" : "Run"}
      destructive={action.locks}
      onConfirm={() => { onClose(); onRun(); }}
    />
  );
}

function ActionRow({ action, chosen, busy, onPress }: { action: Action; chosen: boolean; busy: boolean; onPress: () => void }) {
  const { label, known, text, needsTable, locks } = action;
  const blocked = needsTable && !chosen;
  return (
    <li className="flex flex-wrap items-center gap-3 border-b py-2.5 last:border-b-0">
      <div className="min-w-0 flex-1 basis-60">
        <h3><b>{label}</b> <span className="text-xs text-muted-foreground">{known}</span></h3>
        <p>{text}</p>
        {locks ? <p className="mt-0.5 flex gap-1.5 text-destructive"><TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />The table cannot be read or changed until this is complete.</p> : <p className="text-xs text-muted-foreground">Tables stay available.</p>}
      </div>
      <Button variant="outline" disabled={busy} aria-label={`${label}: ${blocked ? "choose a table first" : "run"}`} onClick={onPress}>{blocked ? "Choose a table" : `Run${locks || !chosen ? "…" : ""}`}</Button>
    </li>
  );
}

function Running({ name, running, mine }: { name: string; running: UpkeepRunning; mine?: string }) {
  const action = actionIn(running.statement);
  const { pid, user, seconds, may_stop, statement } = running;
  return (
    <li className="grid gap-2 border-b py-2.5 last:border-b-0">
      <p><b>{action?.label ?? "Another operation is running"}</b>{mine && <>: {mine}</>}</p>
      <ProgressBar share={null} label={action?.label ?? "Running"} />
      <p className="text-muted-foreground">Running for {spell(seconds)}. The operation is stopped after 10 minutes. You can leave this page.{action?.command === "reindex" && " If it is stopped early, an invalid index may remain. It is then listed under Health."}</p>
      <StopSession name={name} session={{ pid, user, may_stop, seconds, state: "active", state_seconds: seconds, application: "", query: statement }} />
    </li>
  );
}

function DoneRow({ item, by }: { item: UpkeepDone; by?: string }) {
  const { command, table, done, at, duration_ms: took } = item;
  return (
    <li className="border-b py-2 last:border-b-0">
      <span className="flex items-start gap-1.5 wrap-anywhere">{!done && <CircleX aria-hidden className="mt-0.5 size-4 shrink-0 text-destructive" />}<span className="min-w-0">{actionOf(command).label}: {table ? <code className="text-code">{shortName(table)}</code> : "all tables"}</span></span>
      {!done && <span className="block">{sayWhy(item)}</span>}
      {!done && item.said && <span className="block font-mono text-code wrap-anywhere">{item.said}</span>}
      <span className="block text-xs text-muted-foreground"><When at={at} className={IN_LINE} />{by && ` by ${by}`}{done && took > 0 && `. Duration: ${sayDuration(took)}`}</span>
    </li>
  );
}

/** Tells once how a run ended that was started here or seen running. A short one is over before it is ever seen. */
function useEnds(items: UpkeepDone[] | null | undefined, running: number, started?: string) {
  const seen = useRef<{ running: number; last?: string }>({ running: 0 });
  const last = items?.[0];
  useEffect(() => {
    const before = seen.current;
    const ended = last && last.id !== before.last && running === 0 && (before.running > 0 || last.id === started);
    if (ended) toast({ text: last.done ? `Completed: ${actionOf(last.command).label.toLowerCase()}` : sayWhy(last) });
    seen.current = { running, last: last?.id };
  }, [last, running, started]);
}

interface Props {
  name: string;
  table: string | null;
  onTable: (table: string | null) => void;
}

function useAct(name: string, table: string | null) {
  const start = useStartUpkeep(name);
  const upkeep = useUpkeep(name, start.data?.id);
  const running = upkeep.data?.running ?? [];
  useEnds(upkeep.data?.items, running.length, start.data?.id);
  const run = ({ command }: Action) => start.mutate({ command, table: table ?? undefined });
  return { start, upkeep, running, run };
}

/** What runs, or why nothing was started. It comes into view, as the button may be far below. */
function Now({ name, running, refused }: { name: string; running: UpkeepRunning[]; refused: string }) {
  const box = useRef<HTMLDivElement>(null);
  const shown = running.length > 0 || refused !== "";
  useEffect(() => {
    if (shown) box.current?.scrollIntoView({ block: "center" });
  }, [shown]);
  if (!shown) return null;
  return (
    <div ref={box} className="grid gap-2">
      {refused && <Note tone="error" title="The operation could not be started.">{refused}</Note>}
      {running.length > 0 && <ul aria-label="Running operation" className="rounded-md border px-3">{running.map((r) => <Running key={r.pid} name={name} running={r} mine={scopeOf(r.statement)} />)}</ul>}
    </div>
  );
}

/** Cleaning up by hand. It goes on when the page is left, and what was done before is listed. */
export function UpkeepCard({ name, table, onTable }: Props) {
  const { list, one, known, source } = useChoice(name, table);
  const { start, upkeep, running, run } = useAct(name, table);
  const [asked, setAsked] = useState<Action | null>(null);
  const field = useRef<HTMLDivElement>(null);
  const none = list.all === 0;
  const press = (action: Action) => {
    if (action.needsTable && !table) return field.current?.querySelector<HTMLElement>("button, input")?.click();
    return action.locks || !table ? setAsked(action) : run(action);
  };
  if (none) return <Part title="Maintenance"><p>The database has no tables yet.</p></Part>;
  return (
    <Part title="Maintenance">
      <p>The database maintains itself automatically. Use these operations when Health recommends them, or after large changes.</p>
      <Now name={name} running={running} refused={start.isError ? said(start.error) : ""} />
      <div ref={field}><PickOneField
        label="Table"
        empty="All tables"
        source={source}
        known={known}
        value={table}
        onChange={(id) => onTable(id)}
        note={one && `${Math.round(one.dead_ratio * 100)}% of the rows are dead rows that still use disk space.`}
        help="If no table is selected, the operation runs for the whole database. “Rebuild indexes” and “Shrink table” require a table."
      /></div>
      <ul aria-label="Operations">{ACTIONS.map((a) => <ActionRow key={a.command} action={a} chosen={!!table} busy={start.isPending || running.length > 0} onPress={() => press(a)} />)}</ul>
      {upkeep.data && !upkeep.data.running_known && <Note tone="warn">The running operations could not be loaded. Another operation may be running.</Note>}
      <Before upkeep={upkeep} />
      {asked && <Question action={asked} table={one} tables={list.all ?? 0} bytes={list.rows.length === list.all ? list.rows.reduce((sum, t) => sum + t.size_bytes, 0) : 0} onClose={() => setAsked(null)} onRun={() => run(asked)} />}
    </Part>
  );
}

/** The table in a statement: `VACUUM (ANALYZE) "public"."orders"`. */
export function scopeOf(statement: string): string {
  const name = /((?:"[^"]+"|[\w]+)\.(?:"[^"]+"|[\w]+))\s*;?\s*$/.exec(statement)?.[1];
  return name ? shortName(name.replace(/"/g, "")) : "all tables";
}

function Before({ upkeep }: { upkeep: ReturnType<typeof useUpkeep> }) {
  const items = upkeep.data?.items ?? [];
  const names = useNames(items.map((i) => i.by));
  if (!upkeep.data) return upkeep.isError ? <NotLoaded small what="The previous operations" onRetry={() => void upkeep.refetch()} /> : <Loading />;
  if (items.length === 0) return null;
  return (
    <div>
      <h3 className="font-semibold">History</h3>
      <Few items={items} few={FEW} label={upper("history")} idOf={(i) => i.id}>{(i) => <DoneRow item={i} by={i.by && (names[i.by.toLowerCase()] ?? i.by)} />}</Few>
    </div>
  );
}
