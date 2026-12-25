import { Ban, Copy, Info, Webhook } from "lucide-react";

import { findSources, useRefused, type RefusedLine } from "@/api/admin/hooks/webhookList";
import { useSteps } from "@/api/list";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { ListSheet } from "@/components/ui/list-sheet";
import { Count, When } from "@/components/ui/values";
import { useQuery } from "@tanstack/react-query";
import type { TimeRange } from "@/lib/chartTime";
import type { ListState } from "@/lib/list";
import { useListAddress, type OpenRow } from "@/lib/useListAddress";
import { sayCount, sayWhen } from "@/lib/values";
import { readRange, writeRange } from "@/pages/dashboard/address";
import { copyEventIds, RefusedFacts, sayUnits } from "../shared/RefusedFacts";
import { outcomeTitle, outcomeWords, sourceAt } from "../words";
import { USUAL } from "./address";
import { Time } from "./RequestsTab";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
type List = ReturnType<typeof useRefused>;

const upper = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const sayEvents = ({ event_ids: ids }: RefusedLine) => (ids.length === 0 ? "Not read" : `${ids[0]}${ids.length > 1 ? ` and ${ids.length - 1} more` : ""}`);

const COLUMNS: ListColumn<RefusedLine>[] = [
  { id: "source", label: "Source", text: (r) => r.source, width: 180, order: "text" },
  { id: "at", label: "When", text: (r) => sayWhen(new Date(r.at)), cell: (r) => <When at={r.at} />, width: 130, order: "time" },
  { id: "count", label: "How many", text: (r) => sayCount(r.count), cell: (r) => <Count n={r.count} />, width: 100, order: "amount", number: true },
  { id: "answer", label: "Answer", text: (r) => outcomeWords(r).answer, width: 100, hidden: true },
  { id: "events", label: "Events", text: sayEvents, cell: (r) => <span className={r.event_ids.length ? "line-clamp-2 wrap-anywhere" : "text-muted-foreground"}>{sayEvents(r)}</span>, width: 170 },
];

const rowOf = (r: RefusedLine, open: OpenRow, go: Navigate): ListRow => ({
  id: r.id,
  name: outcomeTitle(r.outcome),
  href: open.href(r.id),
  onOpen: () => open.onOpen(r.id),
  under: upper(r.reason).slice(0, 200),
  line: [r.source, <When key="at" at={r.at} />, ...(r.count > 1 ? [sayUnits(r.count)] : [])],
  only: [{ filter: "source", value: r.source, label: "Only what this source refused" }, { filter: "outcome", value: r.outcome, label: "Only with this reason" }],
  actions: [[
    { id: "details", label: "Details", icon: Info, onSelect: () => open.onOpen(r.id) },
    { id: "ids", label: "Copy the event IDs", icon: Copy, reason: r.event_ids.length ? undefined : "It was refused before its events were read.", onSelect: () => copyEventIds(r) },
    { id: "source", label: "Open the source", icon: Webhook, onSelect: () => go(sourceAt(r.source)) },
  ]],
});

/** More were refused than are listed: a source keeps only the newest lines of each reason. */
function Cut({ list, state }: { list: List; state: ListState }) {
  const facts = list.query.data;
  const outcomes = state.filters.outcome ?? [];
  const cut = Object.entries(facts?.totals ?? {}).filter(([o, n]) => n > (list.total || 0) && n > (facts?.kept ?? 0) && (outcomes.length === 0 || outcomes.includes(o)));
  if (cut.length === 0 || !facts) return null;
  return <p className="text-xs text-muted-foreground">{cut.map(([o, n]) => `${outcomeTitle(o)}: ${sayCount(n)} in this time.`).join(" ")} The newest {facts.kept} rows for each source and reason are listed.</p>;
}

/** What it is a refusal of depends on the kind of its source. */
function useKind(source?: string) {
  const { data } = useQuery({
    queryKey: ["webhook-sources", "listed", "kind", source],
    queryFn: ({ signal }) => findSources(source!, signal),
    enabled: source !== undefined,
    select: ({ items }) => items.find((s) => s.name === source)?.kind,
  });
  return data;
}

function Details({ list, open, state, go }: { list: List; open: OpenRow; state: ListState; go: Navigate }) {
  const line = list.rows.find((r) => r.id === open.id);
  const kind = useKind(line?.source);
  const steps = useSteps({ open, list, state });
  const load = list.load === "loading" ? "loading" : list.load === "failed" ? "failed" : "gone";
  return (
    <ListSheet id={open.id!} icon={Ban} title={line ? outcomeWords(line, kind).title : "What was refused"} what="This row" load={line ? undefined : load} onAgain={list.onAgain} steps={steps} onClose={open.onClose}>
      {line && (
        <>
          <Button type="button" variant="link" className="justify-self-start px-0 wrap-anywhere" onClick={() => go(sourceAt(line.source))}><Webhook aria-hidden />{line.source}</Button>
          <RefusedFacts line={line} kind={kind} />
        </>
      )}
    </ListSheet>
  );
}

/** The requests, messages and rows that sources did not accept, with the reason of each. */
export function RefusedTab({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [chosen, onState, open] = useListAddress(currentPath, onNavigate);
  const range = readRange(chosen.filters.at?.[0] ?? null, USUAL);
  const state = { ...chosen, filters: { ...chosen.filters, at: [writeRange(range)] } };
  const list = useRefused(state);
  const setRange = (next: TimeRange) => onState({ ...state, page: 1, filters: { ...state.filters, at: next.key === USUAL.key ? [] : [writeRange(next)] } });
  return (
    <>
      <ListPage
        {...list}
        within="bar"
        title="Refused requests"
        holds="What was refused"
        nouns={["row", "rows"]}
        icon={Ban}
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "desc" }}
        nameLabel="Reason"
        nameSorts={false}
        ranked={false}
        partFilter="at"
        parts={<Time value={range} compared=" " onChange={setRange} />}
        columns={COLUMNS}
        rowOf={(r) => rowOf(r, open, onNavigate)}
        open={open.id}
        wraps
        filters={[
          { id: "outcome", label: "Reason", options: list.choices("outcome", outcomeTitle) },
          { id: "source", label: "Source", options: list.choices("source") },
          { id: "at", label: "When", kind: "days", elsewhere: true, options: list.choices("at") },
        ]}
        searchLabel="Search by source, reason or event ID"
        notes={<Cut list={list} state={state} />}
        emptyTitle="Nothing was refused in this time"
        empty="When a source does not accept something, it is listed here with the reason."
      />
      {open.id && <Details list={list} open={open} state={state} go={onNavigate} />}
    </>
  );
}
