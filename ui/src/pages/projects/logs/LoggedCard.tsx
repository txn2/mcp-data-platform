import { useState } from "react";

import { useLogEntries, useLogged, useLogs, type Logged, type LogTarget } from "@/api/portal/hooks/logs";
import { sayEntries, sayTotals } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { PartCard } from "../parts";
import type { Navigate } from "../words";
import { EntryTable, type EntryColumn } from "./EntryTable";

const FIRST = 8;
const MORE = 50;

interface Props {
  kind: LogTarget;
  id: string;
  onNavigate: Navigate;
}

/** What is recorded on one epic or work item, the newest day first (#3712). Nothing where nothing is. */
export function LoggedCard(props: Props) {
  const any = useLogs().length > 0;
  const { data, isError, refetch } = useLogged(props.kind, props.id, any);
  const held = (data?.logs ?? []).filter((l) => l.count > 0);
  if (any && isError && !data) return <PartCard title="Logged"><NotLoaded small what="The entries" onRetry={() => void refetch()} /></PartCard>;
  return any && held.length > 0 && <Entries {...props} logged={held} />;
}

const columnsFor = (kind: LogTarget, logs: number): EntryColumn[] => ["day", "person", ...(logs > 1 ? (["log"] as const) : []), ...(kind === "work_item" ? [] : (["on"] as const))];

function Entries({ kind, id, logged, onNavigate }: Props & { logged: Logged[] }) {
  const [limit, setLimit] = useState(FIRST);
  const { data, isError, isPlaceholderData, refetch } = useLogEntries({ kind, id, under: kind !== "work_item", limit });
  return (
    <PartCard title="Logged" said={sayEntries(logged.reduce((n, l) => n + l.count, 0))} side={<Totals logged={logged} />}>
      {data && <EntryTable entries={data.entries} columns={columnsFor(kind, logged.length)} onNavigate={onNavigate} />}
      {!data && (isError ? <NotLoaded small what="The entries" onRetry={() => void refetch()} /> : <Loading label="Loading the entries" />)}
      {data && <ShowMore left={data.total - data.entries.length} busy={isPlaceholderData} onMore={() => setLimit(limit + MORE)} />}
    </PartCard>
  );
}

export const ShowMore = ({ left, busy, onMore }: { left: number; busy: boolean; onMore: () => void }) =>
  left > 0 && <div><Button type="button" variant="link" className="px-0" busy={busy && "Loading…"} onClick={onMore}>Show {sayCount(Math.min(MORE, left))} more</Button></div>;

/** Each log by name where there are several. */
const Totals = ({ logged }: { logged: Logged[] }) => (
  <span className="flex flex-wrap justify-end gap-x-3">
    {logged.map((l) => (logged.length > 1 || l.totals.length > 0) && <span key={l.log}>{logged.length > 1 && <span className="text-muted-foreground">{l.label} </span>}<b className="tabular-nums">{sayTotals(l)}</b></span>)}
  </span>
);
