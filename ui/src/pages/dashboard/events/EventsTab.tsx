import * as React from "react";
import { Download, History, ListFilter, User } from "lucide-react";

import { useEvent, useEvents, type EventRow } from "@/api/admin/hooks/events";
import { useListViews } from "@/api/portal/hooks/listViews";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter as Filter, type ListRow } from "@/components/ui/list";
import { dayColumn } from "@/components/ui/list-days";
import type { ListView } from "@/components/ui/list-views";
import { Status } from "@/components/ui/status";
import { formatUser } from "@/lib/formatUser";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useLatest } from "@/lib/useLatest";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayDuration, shortId } from "@/lib/values";
import { listPath } from "../address";
import type { TabProps } from "../DashboardPage";
import { EventSheet, RESULTS } from "./EventSheet";
import { ExportSheet } from "./ExportSheet";
import { EVENT_KINDS } from "./words";

const READY: ListView[] = [
  { id: "failed", name: "Failed in the last 24 hours", look: { ...EMPTY_LIST, filters: { at: ["24h"], st: ["failed"] } } },
  { id: "waited", name: "Waiting for a person", look: { ...EMPTY_LIST, filters: { st: ["waited"] } } },
  { id: "programs", name: "Program calls", look: { ...EMPTY_LIST, filters: { src: ["rest"] } } },
];

/** What asked, for whoever chooses one in the filter. */
const SOURCES: Partial<Record<string, string>> = {
  mcp: "An assistant of a person (MCP)",
  portal: "An action in the portal",
  script: "An automation run",
  endpoint: "A request to an endpoint of an automation",
  rest: "An external program that uses the API",
};

/** Filters that only a link sets, by the word the chip says. */
const LINKED: Record<string, [label: string, value: string]> = {
  sess: ["Session", "This session"],
  secret: ["Secret", "One secret"],
  handler: ["Handler", "One handler"],
};

const whyOrPurpose = (e: EventRow) => (e.result === "failed" ? (e.reason_name ?? "Not recorded") : (e.purpose ?? "None given"));

function Purpose({ row }: { row: EventRow }) {
  const quiet = row.result !== "failed" && !row.purpose;
  return <span className={quiet ? "text-muted-foreground" : undefined}>{whyOrPurpose(row)}</span>;
}

const took = (e: EventRow) => (e.result === "waited" ? "Did not run" : sayDuration(e.took_ms));

function columnsOf(nameOf: (person: string) => string): ListColumn<EventRow>[] {
  return [
    dayColumn("at", "Time", (e) => e.at),
    { id: "st", label: "Result", text: (e) => RESULTS[e.result].word, cell: (e) => <Status word={RESULTS[e.result].word} tone={RESULTS[e.result].tone} />, width: 96 },
    { id: "by", label: "Person", text: (e) => nameOf(e.person), width: 150, order: "text" },
    { id: "why", label: "Purpose or error", text: whyOrPurpose, cell: (e) => <Purpose row={e} />, width: 220 },
    { id: "con", label: "Connection", text: (e) => e.connection || "None", width: 140, order: "text" },
    { id: "ms", label: "Duration", text: took, width: 92, order: "amount", number: true },
    { id: "src", label: "Source", text: (e) => e.source_name, width: 120, order: "text" },
    { id: "persona", label: "Persona", text: (e) => e.persona || "None", width: 130, order: "text", hidden: true },
    { id: "kind", label: "Tool type", text: (e) => e.kind_name, width: 130, order: "text", hidden: true },
    { id: "enr", label: "Enriched", text: (e) => (e.background ? "Yes" : "No"), width: 130, hidden: true },
  ];
}

/** Nothing was asked of the list: no words, no filter and no saved view. */
const isPlain = ({ q, filters, view }: ListState) => q === "" && !view && !Object.values(filters).some((v) => v.length);

const lastDay = (state: ListState): ListState => ({ ...state, filters: { ...state.filters, at: ["24h"] } });

/**
 * The list opens on the last 24 hours, as a filter like any other: the log is
 * long, and reading all of it takes a while (#3613). An address that asks for
 * something shows exactly that.
 */
function useEventsAddress(currentPath: string, onNavigate: TabProps["onNavigate"]) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const [starts, setStarts] = React.useState(() => isPlain(state));
  const start = useLatest(() => onState(lastDay(state)));
  React.useEffect(() => {
    if (!starts) return;
    start.current();
    setStarts(false);
  }, [starts, start]);
  return [starts ? lastDay(state) : state, onState, open] as const;
}

/** Everything the platform recorded, one by one (#3439). */
export function EventsTab({ currentPath, onNavigate }: TabProps) {
  const [state, onState, open] = useEventsAddress(currentPath, onNavigate);
  const list = useEvents(state);
  const one = useEvent({ state, open, list });
  const views = useListViews("events", READY);
  const [exporting, setExporting] = React.useState(false);
  const { choices } = list;
  const nameOf = (person: string) => (person.includes("@") ? list.nameOf(person) : formatUser(person));

  const linked = Object.entries(LINKED).filter(([id]) => state.filters[id]?.length).map(([id, [label, value]]): Filter => ({
    id, label, options: (state.filters[id] ?? []).map((v) => ({ value: v, label: id === "sess" ? `${value} (${shortId(v)})` : value })),
  }));
  const filters: Filter[] = [
    { id: "at", label: "Time", kind: "days", options: choices("at") },
    { id: "st", label: "Result", options: choices("st").map((o) => ({ ...o, help: RESULTS[o.value as EventRow["result"]]?.help })) },
    { id: "by", label: "Person", options: choices("by", (v) => (v && !v.includes("@") ? formatUser(v) : undefined)) },
    { id: "tool", label: "Tool", options: choices("tool") },
    { id: "con", label: "Connection", options: choices("con") },
    { id: "cat", label: "Error type", options: choices("cat") },
    { id: "src", label: "Source", options: choices("src").map((o) => ({ ...o, help: SOURCES[o.value] })) },
    { id: "persona", label: "Persona", options: choices("persona") },
    { id: "kind", label: "Tool type", options: choices("kind") },
    { id: "event", label: "Event type", options: choices("event", (v) => EVENT_KINDS[v]) },
    { id: "key", label: "API key", options: choices("key") },
    ...linked,
  ];

  const rowOf = (e: EventRow): ListRow => ({
    id: e.id,
    name: e.title,
    href: open.href(e.id),
    onOpen: () => open.onOpen(e.id),
    line: [<Status key="st" word={RESULTS[e.result].word} tone={RESULTS[e.result].tone} />, nameOf(e.person), e.connection, whyOrPurpose(e)].filter(Boolean),
    only: [
      { filter: "by", value: e.person, label: "Show only events of this person", icon: User },
      ...(e.session ? [{ filter: "sess", value: e.session, label: "Show only events of this session", icon: ListFilter }] : []),
    ],
  });

  const kept = list.query.data?.kept_days;
  const atLeast = list.query.data?.capped;
  return (
    <>
      <ListPage
        {...list}
        within="tab"
        title="Events"
        nouns={["event", "events"]}
        icon={History}
        intro={kept ? `Events are kept for ${plural(kept, "day")}.` : undefined}
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "desc" }}
        nameLabel="Tool"
        ranked={false}
        nameSorts={false}
        atLeast={atLeast}
        allAtLeast={atLeast || (list.all ?? 0) >= 10_000}
        columns={columnsOf(nameOf)}
        rowOf={rowOf}
        open={open.id}
        wraps
        filters={filters}
        searchLabel="Search by person, tool, purpose or error"
        views={views}
        action={list.total > 0 && <Button type="button" variant="outline" onClick={() => setExporting(true)}><Download aria-hidden />Export…</Button>}
        empty="Tool calls appear here."
      />
      {open.id && <EventSheet {...one} onNavigate={onNavigate} onOnly={(sess) => onNavigate(listPath("/admin/audit/events", undefined, { sess }))} />}
      {exporting && <ExportSheet state={state} total={list.total} atLeast={Boolean(atLeast)} onClose={() => setExporting(false)} />}
    </>
  );
}
