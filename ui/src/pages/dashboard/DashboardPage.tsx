import * as React from "react";
import { TriangleAlert } from "lucide-react";

import { useApiActivity, useAttention } from "@/api/admin/hooks/dashboard";
import { PageTitle } from "@/components/patterns/PageTitle";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { Loading, Note } from "@/components/ui/say";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { momentsFrom } from "@/lib/chartTime";
import { DASHBOARD_TABS, readPlace, tabPath, withRange, type DashboardPlace, type TabId } from "./address";
import { Attention } from "./Attention";
import { sayTroubles } from "./troubles";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

export interface TabProps {
  place: DashboardPlace;
  currentPath: string;
  onNavigate: Navigate;
}

// Each tab is read when it is shown: the lists and the charts are large.
const PAGES: Record<TabId, React.LazyExoticComponent<React.ComponentType<TabProps>>> = {
  mcp: React.lazy(() => import("./mcp/McpTab").then((m) => ({ default: m.McpTab }))),
  api: React.lazy(() => import("./api/ApiTab").then((m) => ({ default: m.ApiTab }))),
  health: React.lazy(() => import("./health/HealthTab").then((m) => ({ default: m.HealthTab }))),
  indexing: React.lazy(() => import("./indexing/IndexingTab").then((m) => ({ default: m.IndexingTab }))),
  events: React.lazy(() => import("./events/EventsTab").then((m) => ({ default: m.EventsTab }))),
  delivery: React.lazy(() => import("./delivery/DeliveryTab").then((m) => ({ default: m.DeliveryTab }))),
};

/** The time, on the tabs whose numbers are of a time. What it counts for is said where that is not everything. */
const TIMED: Partial<Record<TabId, string | undefined>> = { mcp: undefined, health: "For the charts and the site traffic" };

const OFFERED = ["1h", "6h", "24h", "7d"] as const;

type TimeProps = TabProps & { compared?: string };

const Time = ({ place: { range }, currentPath, onNavigate, compared }: TimeProps) => (
  <TimeRangeControl ranges={OFFERED} value={range} compared={compared} onChange={(next) => onNavigate(withRange(currentPath, next), { replace: true })} />
);

/** The metrics server may have been away for a part of the time. */
function ApiTime(props: TabProps) {
  const { at, connection, endpoint } = props.place;
  const steps = useApiActivity(at, connection, endpoint).data?.steps ?? [];
  const missing = steps.filter((s) => !s.measured).length;
  if (missing === 0) return <Time {...props} />;
  const { step } = momentsFrom(steps.map((s) => s.at));
  const what = /^\d/.test(step) ? "Some of this time was" : `${missing} of ${steps.length} ${step}s ${missing === 1 ? "was" : "were"}`;
  return <Time {...props} compared={`${what} not measured, so nothing is compared.`} />;
}

function TabRow({ current, marked, onGo }: { current: TabId; marked: ReadonlySet<TabId>; onGo: (id: TabId) => void }) {
  return (
    <Tabs value={current} onValueChange={(id) => onGo(id as TabId)} activationMode="manual">
      <TabsList aria-label="Parts of the Dashboard" className="max-md:grid max-md:grid-cols-3 max-md:border-b-0">
        {DASHBOARD_TABS.map(({ id, name }) => (
          <TabsTrigger key={id} value={id} className="max-md:min-w-0 max-md:border-b-2 max-md:border-b-border max-md:px-1 max-md:text-center max-md:whitespace-normal">
            {name}
            {marked.has(id) && <><TriangleAlert aria-hidden className="size-3.5! text-warn" /><span className="sr-only">, needs attention</span></>}
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}

/** Whether something is wrong, what, and the numbers behind it (#3435 to #3440). */
export function DashboardPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const place = readPlace(currentPath);
  const { tab, lost, at } = place;
  const shown: TabProps = { place, currentPath, onNavigate };
  const attention = useAttention();
  const troubles = sayTroubles(attention.data?.items ?? []);
  const Shown = PAGES[tab.id];
  const go = (id: TabId) => {
    const to = DASHBOARD_TABS.find((t) => t.id === id)!;
    if (id !== tab.id || lost) onNavigate(tabPath(to, at));
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <PageTitle>Dashboard</PageTitle>
      {lost && <Note>There is no tab with this address. This is MCP, the first one.</Note>}
      <Attention key={tab.id} read={attention} troubles={troubles} first={tab.id === "mcp"} onNavigate={onNavigate} />
      <TabRow current={tab.id} marked={new Set(troubles.map((t) => t.tab))} onGo={go} />
      <section aria-label={tab.name} className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <p className="text-muted-foreground">{tab.about}</p>
        {tab.id === "api" ? <ApiTime {...shown} /> : tab.id in TIMED && <Time {...shown} compared={TIMED[tab.id]} />}
        <React.Suspense fallback={<Loading />}><Shown {...shown} /></React.Suspense>
      </section>
    </div>
  );
}
