import { useState, type ReactNode } from "react";
import { Globe, History as HistoryIcon, Link2, Package, Settings, Users, type LucideIcon } from "lucide-react";

import { useSiteHistory, type HistoryKind, type SiteEvent } from "@/api/sites/history";
import type { Site } from "@/api/sites/site";
import { Pager } from "@/components/patterns/Pager";
import { Button } from "@/components/ui/button";
import type { ListFilter } from "@/components/ui/list-filters";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { dayHeading, hourOf } from "@/lib/discussion";
import { isNarrowed } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount, sayMomentInFull } from "@/lib/values";
import { FilterBar } from "../FilterBar";
import type { SitePageProps } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { Quiet } from "../parts";
import type { Navigate } from "../words";
import { Happened } from "./Happened";

const KINDS: Record<HistoryKind, [string, LucideIcon]> = {
  releases: ["Releases", Package],
  online: ["Online and offline", Globe],
  access: ["Access", Users],
  domains: ["Domains", Link2],
  settings: ["Settings", Settings],
};
/** Fewer than this are read at a glance. */
const FEW = 5;

/** What happened to a site, and who did it (#3398). */
export function HistoryPage({ site, location, onNavigate }: SitePageProps) {
  const [state, onState] = useListAddress(location, onNavigate);
  const list = useSiteHistory(site.name, state);
  const { data } = list.query;
  if (!data) return list.query.isError ? <NotLoaded what="The history" onRetry={() => void list.query.refetch()} /> : <Loading label="Loading the history"><LoadingRows rows={8} /></Loading>;
  if (data.all === 0) return <Say icon={HistoryIcon} title="Nothing has happened yet">Each release, promotion and change to this site is listed here, with the person who made it.</Say>;
  const narrowed = isNarrowed(state);
  const filters: ListFilter[] = [
    { id: "environment", label: "Environment", options: list.choices("environment", (v) => (site.environments.some((e) => e.name === v) ? undefined : `${v}, no longer exists`)) },
    { id: "kind", label: "Kind of change", options: list.choices("kind", (v) => KINDS[v as HistoryKind]?.[0]) },
    { id: "person", label: "Person", options: list.choices("person") },
    { id: "at", label: "Time", kind: "days", options: list.choices("at") },
  ];
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-3" aria-labelledby="site-history">
      <h2 id="site-history" className="text-base font-semibold">History</h2>
      {(data.all >= FEW || narrowed) && <FilterBar filters={filters} state={state} onState={onState} />}
      {list.pageFailed && <Note tone="error" title="The newest answer did not load."><Button type="button" variant="link" className="px-1" onClick={list.onAgain}>Try again</Button></Note>}
      <p role="status" className="text-muted-foreground">{narrowed ? `${sayCount(data.total)} of ${plural(data.all, "change")}` : plural(data.all, "change")}</p>
      {data.total === 0 ? <p>No change matches these filters.</p> : <Days events={list.rows} site={site} onNavigate={onNavigate} />}
      {data.total > data.per_page && <Pager page={state.page} perPage={data.per_page} total={data.total} onPage={(page) => onState({ ...state, page })} />}
    </section>
  );
}

function Days({ events, site, onNavigate }: { events: SiteEvent[]; site: Site; onNavigate: Navigate }) {
  const now = new Date();
  const days = new Map<string, SiteEvent[]>();
  for (const e of events) {
    const day = dayHeading(new Date(e.at), now);
    days.set(day, [...(days.get(day) ?? []), e]);
  }
  return (
    <>
      {[...days].map(([day, list]) => (
        <section key={day} aria-label={day} className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
          <h3 className="font-semibold">{day}</h3>
          <ul className="divide-y rounded-md border bg-card px-3.5">{list.map((e) => <Line key={e.id} event={e} now={now} site={site} onNavigate={onNavigate} />)}</ul>
        </section>
      ))}
    </>
  );
}

function Line({ event: e, now, site, onNavigate }: { event: SiteEvent; now: Date; site: Site; onNavigate: Navigate }) {
  const [, Icon] = KINDS[e.kind];
  const at = new Date(e.at);
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5 py-2.5 md:grid-cols-[auto_minmax(0,1fr)_auto]">
      <Icon aria-hidden className="mt-0.75 size-4 text-muted-foreground" />
      <div className="grid min-w-0 gap-1">
        <p className="wrap-anywhere"><b className="font-semibold"><PersonName email={e.by} start /></b> <Happened event={e} site={site} onNavigate={onNavigate} /></p>
        <Said event={e} />
        <How event={e} />
      </div>
      <time dateTime={e.at} title={sayMomentInFull(at)} className="text-muted-foreground max-md:col-start-2">{hourOf(at, now)}</time>
    </li>
  );
}

const LONG = 220;

/** The note of the release, or the message visitors saw. */
function Said({ event: e }: { event: SiteEvent }) {
  const [all, setAll] = useState(false);
  const text = (e.kind === "online" && e.action === "offline" ? e.detail : e.note)?.trim();
  if (!text) return null;
  const long = text.length > LONG;
  return (
    <p className="border-l-2 pl-3 whitespace-pre-line wrap-anywhere">
      {long && !all ? `${text.slice(0, LONG - 20).replace(/\s+\S*$/, "")}…` : text}
      {long && <Button type="button" variant="link" className="px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>}
    </p>
  );
}

function How({ event: e }: { event: SiteEvent }) {
  const said: ReactNode[] = [];
  if (e.by_agent) said.push(<span key="agent">An assistant did this for <PersonName email={e.by} />.</span>);
  if (e.approved_by) said.push(<span key="approved"><PersonName email={e.approved_by} start /> approved it.</span>);
  if (e.removed) said.push(<span key="gone">This site no longer has {e.environments.length === 1 ? `an environment called ${e.environments[0]}` : "one of these environments"}.</span>);
  if (said.length === 0) return null;
  return <Quiet className="flex flex-wrap gap-x-1.5">{said}</Quiet>;
}
