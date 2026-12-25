import { CircleStop, Eye, History } from "lucide-react";

import { useRuns } from "@/api/automations/runs";
import type { ListedRun } from "@/api/automations/types";
import { useListViews } from "@/api/portal/hooks/listViews";
import { PageTitle } from "@/components/patterns/PageTitle";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { useIsMobile } from "@/hooks/useIsMobile";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { SectionTabs } from "../parts/SectionTabs";
import { Segments } from "../parts/Segments";
import { useChosen } from "../parts/useChosen";
import { useParams } from "../parts/useParams";
import { useYou } from "../parts/useYou";
import { baseOf, type Base } from "../routes";
import type { Navigate } from "../words";
import { Charts, type ToRuns } from "./Charts";
import { columnsOf, filtersOf, rowOf } from "./rowOf";
import { useRunDoing } from "./useRunDoing";

const READY: ListView[] = [
  { id: "failed", name: "Failed in the last 7 days", look: { ...EMPTY_LIST, filters: { when: ["7d"], result: ["failed", "refused"] } } },
  { id: "slow", name: "Slowest first", look: { ...EMPTY_LIST, sort: { key: "took", dir: "desc" } } },
];

type Show = "all" | "attention" | "running" | "to_approve";

const EMPTY: Record<Show, { title: string; text: string }> = {
  all: { title: "No automation has run yet", text: "Start an automation by hand, or give it a schedule. Its runs then appear here." },
  attention: { title: "No run needs attention", text: "Each automation that failed has worked again, or someone has looked at the failure." },
  running: { title: "Nothing is running", text: "Runs appear here while they work, and while they wait to start." },
  to_approve: { title: "No run waits for approval", text: "Some automations ask a person before they change data. Those requests appear here." },
};

/** Which runs the segments chose, and the automations whose runs are hidden. Neither is a filter in the bar. */
function usePart(state: ListState, onState: (s: ListState) => void) {
  const { show, hide = [], ...filters } = state.filters;
  const now = (show?.[0] ?? "all") as Show;
  const put = (next: ListState, s: Show, hidden: string[]) => onState({ ...next, filters: { ...next.filters, show: s === "all" ? [] : [s], hide: hidden } });
  const fresh = { ...state, filters, page: 1 };
  return {
    now,
    hidden: hide,
    shown: { ...state, filters },
    onShown: (next: ListState) => put(next, now, hide),
    onShow: (s: Show) => put(fresh, s, hide),
    onHide: (hidden: string[]) => put({ ...fresh, filters: { ...filters, automation: (filters.automation ?? []).filter((a) => !hidden.includes(a)) } }, now, hidden),
    onOnly: (automation: string) => put({ ...fresh, filters: { ...filters, automation: [automation] } }, now, hide.filter((h) => h !== automation)),
  };
}

type Part = ReturnType<typeof usePart>;

const labelOf = (v: Show, n: number, long = false) => ({ all: long ? "All runs" : "All", attention: `Need attention ${sayCount(n)}`, running: `Running ${sayCount(n)}`, to_approve: `To approve ${sayCount(n)}` })[v];

function ShowSwitch({ part: { now, onShow }, count }: { part: Part; count: (v: string) => number }) {
  const phone = useIsMobile();
  const values: Show[] = ["all", "attention", "running", "to_approve"];
  return <Segments now={now} onShow={onShow} options={values.map((v) => [v, labelOf(v, count(v), phone)])} />;
}

const AsSwitch = ({ charts, onCharts }: { charts: boolean; onCharts: (on: boolean) => void }) => (
  <SegmentedControl className="ml-auto" label="Shown as" value={charts ? "charts" : "list"} onChange={(v) => onCharts(v === "charts")} options={[{ value: "list", label: "List", text: "List" }, { value: "charts", label: "Charts", text: "Charts" }]} />
);

function Hidden({ part: { hidden, onHide }, nameOf }: { part: Part; nameOf: (id: string) => string | undefined }) {
  if (hidden.length === 0) return null;
  const [first] = hidden;
  const name = hidden.length === 1 ? nameOf(first!) : undefined;
  return <p className="flex flex-wrap items-center gap-x-3">Runs of {name ? <b>“{name}”</b> : plural(hidden.length, "automation")} are hidden<Button type="button" variant="link" className="px-0" onClick={() => onHide([])}>Show them</Button></p>;
}

function useSelection(rows: ListedRun[], stop: (list: ListedRun[]) => void, look: (list: ListedRun[]) => void) {
  const { chosen, ...chose } = useChosen(rows);
  return {
    ...chose,
    actions: [[
      { id: "look", label: "Mark failures as looked at…", icon: Eye, onSelect: () => look(chosen()) },
      { id: "stop", label: "Stop the runs…", icon: CircleStop, onSelect: () => stop(chosen()) },
    ]],
  };
}

/** An empty list says which runs were asked for, and how to see the others. */
function emptyOf(part: Part, base: Base, onNavigate: Navigate) {
  const { title, text } = part.hidden.length > 0 ? { title: "No other runs", text: "" } : EMPTY[part.now];
  const narrowed = part.now !== "all" || part.hidden.length > 0;
  const go = narrowed ? () => { part.onHide([]); part.onShow("all"); } : () => onNavigate(base);
  return { emptyTitle: title, empty: <>{text}<span className="mt-2 block"><Button type="button" variant="link" className="px-0" onClick={go}>{narrowed ? "Show all runs" : "Go to Automations"}</Button></span></> };
}

const sayKept = (list?: { kept_days?: number }) => `Each time an automation starts is one run.${list?.kept_days ? ` Runs are kept for ${plural(list.kept_days, "day")}.` : ""}`;

interface PageProps {
  currentPath: string;
  onNavigate: Navigate;
}

function RunList({ currentPath, onNavigate, admin, onCharts }: PageProps & { admin: boolean; onCharts: () => void }) {
  const base = baseOf(currentPath);
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const part = usePart(state, onState);
  const list = useRuns(state);
  const views = useListViews("runs", READY);
  const nameOf = useYou(list.nameOf);
  const doing = useRunDoing({ base, onNavigate });
  const phone = useIsMobile();
  const selection = useSelection(list.rows, doing.stop, doing.look);
  const { data } = list.query;
  const count = (v: string) => data?.filters.show?.find((s) => s.value === v)?.count ?? 0;
  const known = (id: string) => [...(data?.filters.automation ?? []), ...(data?.filters.hide ?? [])].find((f) => f.value === id)?.label;
  return (
    <>
      <ListPage
        {...list}
        all={part.now === "all" ? data?.all : count(part.now)}
        title="Automations"
        holds="Runs"
        nouns={["run", "runs"]}
        icon={History}
        intro={phone ? undefined : sayKept(data)}
        state={part.shown}
        onState={part.onShown}
        startSort={{ key: "started", dir: "desc" }}
        nameLabel="Automation"
        columns={columnsOf(nameOf, admin)}
        rowOf={(r) => rowOf(r, { base, nameOf, admin, go: onNavigate, stop: doing.stop, look: doing.look, again: doing.again, only: part.onOnly, hide: (id) => part.onHide([...part.hidden, id]) })}
        wraps
        searchLabel="Search runs"
        views={views}
        filters={filtersOf(list, admin)}
        parts={
          <>
            <SectionTabs at="runs" currentPath={currentPath} onNavigate={onNavigate} />
            <div className="flex items-center justify-between gap-2">
              {data && data.all > 0 && <ShowSwitch part={part} count={count} />}
              {admin && <AsSwitch charts={false} onCharts={onCharts} />}
            </div>
          </>
        }
        tools={phone && part.now === "all" && count("attention") > 0 && <Button type="button" variant="outline" onClick={() => part.onShow("attention")}>{labelOf("attention", count("attention"))}</Button>}
        notes={<Hidden part={part} nameOf={known} />}
        selection={selection}
        {...emptyOf(part, base, onNavigate)}
      />
      {doing.over}
    </>
  );
}

/** Every run of every automation, one by one or in numbers (#3401). */
export function RunsPage({ currentPath, onNavigate }: PageProps) {
  const admin = useAuthStore((s) => s.isAdmin());
  const { get, set } = useParams(currentPath, onNavigate);
  const base = baseOf(currentPath);
  if (!admin || get("as") !== "charts") return <RunList currentPath={currentPath} onNavigate={onNavigate} admin={admin} onCharts={() => set({ as: "charts" })} />;
  const toRuns: ToRuns = (filters, sort) => {
    const q = new URLSearchParams(Object.entries(filters).map(([k, v]) => [`f.${k}`, v]));
    if (sort) q.set("sort", sort);
    onNavigate(`${base}/runs?${q}`);
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <div>
        <PageTitle>Automations</PageTitle>
        <p className="mt-1 text-muted-foreground">The numbers of all automations on this portal. Open a number to see its runs.</p>
      </div>
      <SectionTabs at="runs" currentPath={currentPath} onNavigate={onNavigate} />
      <div className="flex"><AsSwitch charts onCharts={() => set({ as: null, at: null })} /></div>
      <Charts currentPath={currentPath} onNavigate={onNavigate} toRuns={toRuns} schedules={`${base}/schedules`} />
    </div>
  );
}
