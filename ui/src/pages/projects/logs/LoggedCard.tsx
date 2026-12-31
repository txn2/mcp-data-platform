import { useState } from "react";

import { useLogEntries, useLogged, useLogs, type Logged, type LogEntry, type LogTarget } from "@/api/portal/hooks/logs";
import { sayEntries } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { PartCard } from "../parts";
import type { Navigate } from "../words";
import { EntryTable, type EntryColumn, type EntryField } from "./EntryTable";

const FIRST = 8;
const MORE = 50;

interface Props {
  kind: LogTarget;
  id: string;
  onNavigate: Navigate;
}

/**
 * What is recorded on one epic or work item, a card for each logbook under its
 * own name, the newest day first (#3712, #3736). Nothing where nothing is.
 */
export function LoggedCard(props: Props) {
  const logs = useLogs();
  const any = logs.length > 0;
  const { data, isError, refetch } = useLogged(props.kind, props.id, any);
  const held = (data?.logs ?? []).filter((l) => l.count > 0);
  if (any && isError && !data) return <PartCard title="Entries"><NotLoaded small what="The entries" onRetry={() => void refetch()} /></PartCard>;
  return any && held.map((l) => <Entries key={l.log} {...props} logged={l} order={logs.find((x) => x.key === l.log)?.fields.map((f) => f.key) ?? []} />);
}

const FIGURES = ["duration", "number", "whole_number", "money"];

/** The fields that some entry holds, as the logbook has them. One that was retired is no longer in it, and comes last. */
function fieldsIn(entries: LogEntry[], order: string[]): EntryField[] {
  const held = new Map(entries.flatMap((e) => e.values.map((v) => [v.field, { key: v.field, label: v.label, number: FIGURES.includes(v.type) }] as const)));
  return [...order.flatMap((key) => held.get(key) ?? []), ...[...held.values()].filter((f) => !order.includes(f.key))];
}

const columnsFor = (kind: LogTarget): EntryColumn[] => ["day", "person", ...(kind === "work_item" ? [] : (["on"] as const))];

function Entries({ kind, id, logged, order, onNavigate }: Props & { logged: Logged; order: string[] }) {
  const [limit, setLimit] = useState(FIRST);
  const { data, isError, isPlaceholderData, refetch } = useLogEntries({ kind, id, log: logged.log, under: kind !== "work_item", limit });
  return (
    <PartCard title={logged.label} said={sayEntries(logged.count)} side={<Totals logged={logged} />}>
      {data && <EntryTable entries={data.entries} fields={fieldsIn(data.entries, order)} columns={columnsFor(kind)} onNavigate={onNavigate} />}
      {!data && (isError ? <NotLoaded small what="The entries" onRetry={() => void refetch()} /> : <Loading label="Loading the entries" />)}
      {data && <ShowMore left={data.total - data.entries.length} busy={isPlaceholderData} onMore={() => setLimit(limit + MORE)} />}
    </PartCard>
  );
}

export const ShowMore = ({ left, busy, onMore }: { left: number; busy: boolean; onMore: () => void }) =>
  left > 0 && <div><Button type="button" variant="link" className="px-0" busy={busy && "Loading…"} onClick={onMore}>Show {sayCount(Math.min(MORE, left))} more</Button></div>;

/** What each of its fields adds up to, by name. Nothing where nothing adds up. */
const Totals = ({ logged: { totals } }: { logged: Logged }) => (
  <span className="flex flex-wrap justify-end gap-x-4">
    {[...new Set(totals.map((t) => t.field))].map((field) => {
      // An amount in two currencies is two totals of one field.
      const of = totals.filter((t) => t.field === field);
      return <span key={field}><span className="text-muted-foreground">{of[0]!.label} </span><b className="tabular-nums">{of.map((t) => t.text).join(", ")}</b></span>;
    })}
  </span>
);
