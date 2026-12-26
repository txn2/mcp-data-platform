import * as React from "react";
import { ChevronRight, Lock, SearchX, Trash2 } from "lucide-react";

import { PageHeader, type Crumb } from "@/components/patterns/PageHeader";
import { useElementWidth } from "@/hooks/useElementWidth";
import type { Tone } from "@/lib/status";
import { sayCount } from "@/lib/values";
import { Button } from "./button";
import { Card } from "./card";
import { NeedsYou, type Need } from "./detail-parts";
import { Loading, NotLoaded, Say } from "./say";
import { Skeleton } from "./skeleton";
import { Status } from "./status";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "./tabs";

export interface DetailTab {
  id: string;
  label: string;
  count?: number;
  content: React.ReactNode;
}

/** Why there is no page to show: it was deleted, or it is not there for this reader. */
export type Gone = { kind: "deleted"; by?: React.ReactNode; restore?: React.ReactNode } | { kind: "closed" } | { kind: "unknown"; why: React.ReactNode };

export interface DetailPageProps {
  /** Where it belongs, the widest first. */
  crumbs: Crumb[];
  name: string;
  /** What kind of thing it is, inside a sentence: "site". */
  word: string;
  /** Whether it works. `why` is the reason for that and nothing else: other facts go in `line`. */
  status?: { word: string; tone?: Tone; why?: React.ReactNode };
  /** A small button or sign beside its name, such as a star. */
  marks?: React.ReactNode;
  /** The few facts people look for first, beside the status where there is room: one `<span>` for each. */
  line?: React.ReactNode;
  /** The main action, others there is room for, and the menu with the rest. */
  actions?: React.ReactNode;
  needs?: Need[];
  /** Something about the page itself, such as a new address. */
  notice?: React.ReactNode;
  /** What it is for: an `EditFact` with `prose`. */
  about?: React.ReactNode;
  /** What is known about it: `SideCard`, `SideFact`, `EditFact` and `SideLinks`. */
  facts?: React.ReactNode;
  /** The fact people look for most, shown while the others are folded away: "Owner Priya Shah". */
  mainFact?: React.ReactNode;
  tabs?: DetailTab[];
  tab?: string;
  onTab?: (tab: string) => void;
  load?: "loading" | "failed";
  onAgain?: () => void;
  gone?: Gone;
  /** Shown inside another page, which has the main heading itself. */
  within?: boolean;
  /** For a page without tabs. */
  children?: React.ReactNode;
}

const BESIDE = 820;

/** The status and the first facts, on one line where there is room. */
const Under = ({ wait, status, line }: Pick<DetailPageProps, "status" | "line"> & { wait: boolean }) => (
  <div className="flex flex-wrap gap-x-3.5 gap-y-0.5">
    <span role="status" className="empty:hidden">{wait ? "Loading…" : status && <Status {...status} className="[&>span:last-child]:text-foreground" />}</span>
    {!wait && line}
  </div>
);

/**
 * One thing: what it is, whether it works, what waits for the reader and what
 * can be done with it. Facts are changed where they are read.
 */
export function DetailPage(props: DetailPageProps) {
  const { crumbs, name, word, status, marks, line, actions, needs = [], notice, about, load, within } = props;
  if (props.gone) return <NotHere {...props} gone={props.gone} />;
  if (load === "failed") return <NoPage crumbs={crumbs} within={within} title={name || `This ${word}`}><NotLoaded what={`This ${word}`} onRetry={props.onAgain} /></NoPage>;
  const wait = load === "loading";
  return (
    <div data-slot="detail-page" className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      {notice}
      <PageHeader
        crumbs={crumbs}
        within={within}
        title={name}
        marks={!wait && marks}
        subtitle={<Under wait={wait} status={status} line={line} />}
        // The menu of the page is there once the thing is: until then its place is kept.
        actions={actions ?? (wait ? <span aria-hidden className="size-control" /> : undefined)}
      />
      {!wait && <NeedsYou needs={needs} />}
      {wait ? <Skeleton className="h-3 w-3/5" /> : about}
      <Main {...props} />
    </div>
  );
}

/** The parts, with the facts beside them, or folded above them where there is no room. */
function Main({ facts, mainFact, ...rest }: DetailPageProps) {
  const box = React.useRef<HTMLDivElement>(null);
  const beside = useElementWidth(box, 1000) >= BESIDE;
  const shown = rest.load === "loading" ? <Card className="gap-3 px-3.5">{["w-2/5", "w-3/5", "w-1/2", "w-2/5"].map((w, i) => <Skeleton key={i} className={`h-3 ${w}`} />)}</Card> : facts;
  const side = shown && <aside aria-label={`Details of ${rest.name}`} className={beside ? "grid grid-cols-[minmax(0,1fr)] gap-3.5" : ""}>{shown}</aside>;
  return (
    <div ref={box} className={beside && side ? "grid grid-cols-[minmax(0,1fr)_17rem] items-start gap-5.5" : "grid grid-cols-[minmax(0,1fr)] gap-3"}>
      {!beside && side && <Folded mainFact={mainFact}>{side}</Folded>}
      <Parts {...rest} />
      {beside && side}
    </div>
  );
}

function Folded({ mainFact, children }: { mainFact?: React.ReactNode; children: React.ReactNode }) {
  return (
    <details data-folded className="group/fold rounded-lg border bg-card">
      <summary className="flex min-h-control cursor-pointer list-none items-center gap-1.5 rounded-lg px-3.5 font-medium outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring [&::-webkit-details-marker]:hidden">
        <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground group-open/fold:rotate-90" />
        Details
        {mainFact && <span className="min-w-0 truncate font-normal text-muted-foreground">{mainFact}</span>}
      </summary>
      {children}
    </details>
  );
}

function Parts({ tabs = [], tab, onTab, word, load, children }: Omit<DetailPageProps, "facts" | "mainFact">) {
  const inside = (content: React.ReactNode) => (load === "loading" ? <Card className="gap-0 px-3.5 py-0"><Loading /></Card> : content);
  const wrap = "grid grid-cols-[minmax(0,1fr)] content-start gap-3.5";
  if (tabs.length === 0) return <div className={wrap}>{inside(children)}</div>;
  return (
    <Tabs value={tab ?? tabs[0]!.id} onValueChange={onTab} className="min-w-0 gap-3.5">
      <TabsList aria-label={`Sections of this ${word}`}>
        {tabs.map((t) => <TabsTrigger key={t.id} value={t.id}>{t.label}{Boolean(t.count) && load !== "loading" && <span className="font-normal text-muted-foreground">{sayCount(t.count!)}</span>}</TabsTrigger>)}
      </TabsList>
      {tabs.map((t) => <TabsContent key={t.id} value={t.id} className={wrap}>{inside(t.content)}</TabsContent>)}
    </Tabs>
  );
}

function NoPage({ crumbs, title, within, children }: { crumbs: Crumb[]; title: string; within?: boolean; children: React.ReactNode }) {
  return (
    <div data-slot="detail-page" className="grid max-w-190 grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader crumbs={crumbs} title={title} within={within} />
      <Card className="px-5 py-0">{children}</Card>
    </div>
  );
}

function NotHere({ crumbs, name, word, gone, within }: DetailPageProps & { gone: Gone }) {
  const up = crumbs[0];
  const back = up && <Button type="button" onClick={up.onOpen}>Go to {up.label}</Button>;
  if (gone.kind === "closed") {
    return (
      <NoPage crumbs={crumbs} within={within} title="You do not have access">
        <Say icon={Lock} title={`This ${word} is not shared with you or does not exist`} actions={back}>Check the address or ask the owner for access.</Say>
      </NoPage>
    );
  }
  if (gone.kind === "unknown") return <NoPage crumbs={crumbs} within={within} title={name}><Say icon={SearchX} title={`This ${word} was not found`} actions={back}>{gone.why}</Say></NoPage>;
  return (
    <NoPage crumbs={crumbs} within={within} title={name}>
      <Say icon={Trash2} title={`This ${word} was deleted`} actions={<>{gone.restore}{back}</>}>{gone.by}{!gone.restore && " It cannot be restored."}</Say>
    </NoPage>
  );
}
