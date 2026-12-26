import { useMemo, useRef, useState } from "react";
import { Package } from "lucide-react";

import { useNewestReleases } from "@/api/applications/moves";
import { useAppDiagram, type AppDiagram } from "@/api/applications/parts";
import type { Finding, Release } from "@/api/applications/types";
import { Button } from "@/components/ui/button";
import { ShowAs } from "@/components/ui/document-parts";
import { Loading, Note, NotLoaded, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet } from "@/components/ui/sheet";
import { useElementWidth } from "@/hooks/useElementWidth";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import type { AppPage } from "../page/asks";
import { useQueryPart } from "../parts/useQueryPart";
import { namedAutomations, pageOf, sentence } from "../words";
import { Drawing, FlowShape } from "./Drawing";
import { FlowList } from "./FlowList";
import { ItemFacts, ItemSide, type ItemDoing } from "./ItemSide";
import { layOut } from "./layOut";
import { condensed, flowOf, MANY, nodePath, sayDifferent, standsFor, type AppFlow, type Item } from "./items";

const NEWEST = "latest";
const OFFERED = 100;
const NOTE = 60;
/** From this width on, the panel stands beside the drawing. */
const BESIDE = 1000;
/** The panel and the room before it. */
const PANEL = 19 * 16 + 20;

const cut = (text: string) => (text.length > NOTE ? `${text.slice(0, NOTE - 1)}…` : text);

function ReleaseSelect({ value, releases, onChange }: { value: string; releases: Release[]; onChange: (value: string) => void }) {
  const known = value === NEWEST || releases.some((r) => String(r.number) === value);
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger aria-label="Version shown" className="w-fit max-w-full"><SelectValue>{value === NEWEST ? "Newest versions" : `Release ${value}`}</SelectValue></SelectTrigger>
      <SelectContent>
        <SelectItem value={NEWEST}>Newest versions, released or not</SelectItem>
        {!known && <SelectItem value={value}>Release {value}</SelectItem>}
        {releases.map((r) => <SelectItem key={r.number} value={String(r.number)}>Release {r.number}{r.note ? `, ${cut(r.note)}` : ""}</SelectItem>)}
      </SelectContent>
    </Select>
  );
}

function Problem({ finding: f, onShow, onOpen }: { finding: Finding; onShow?: (node: string) => void; onOpen: (path: string) => void }) {
  return (
    <>
      <p>{sentence(f.message)}{f.blocks && " Fix this before the next release."}</p>
      <div className="mt-0.5 flex flex-wrap gap-x-4">
        {f.node && onShow && <Button type="button" variant="link" className={LIKE_LINK} onClick={() => onShow(f.node!)}>Show it</Button>}
        {namedAutomations(f).map(({ path, label }) => <Button key={path} type="button" variant="link" className={LIKE_LINK} onClick={() => onOpen(path)}>Open “{label}”</Button>)}
      </div>
    </>
  );
}

const LIKE_LINK = "px-0 font-normal no-underline hover:underline";
const FEW = 2;

/** What is wrong, each with the way to its place in the drawing. */
function Problems({ findings, onShow, onOpen }: { findings: Finding[]; onShow?: (node: string) => void; onOpen: (path: string) => void }) {
  const [all, setAll] = useState(false);
  if (findings.length === 0) return null;
  // What stops a release comes first.
  const sorted = [...findings].sort((a, b) => Number(b.blocks) - Number(a.blocks));
  return (
    <Note tone="error" title={plural(findings.length, "problem")}>
      <ul className="grid gap-1.5">{(all ? sorted : sorted.slice(0, FEW)).map((f) => <li key={`${f.node}${f.message}`}><Problem finding={f} onShow={onShow} onOpen={onOpen} /></li>)}</ul>
      {!all && findings.length > FEW && <Button type="button" variant="link" className={LIKE_LINK} onClick={() => setAll(true)}>Show all {findings.length} problems</Button>}
    </Note>
  );
}

const numberIn = (text: string | null) => (text && /^\d+$/.test(text) ? text : undefined);
/** The release before the shown version: the last one for the newest versions. */
const beforeOf = (version: string, last: number | undefined) => (version === NEWEST ? last : Number(version) - 1) || "";

/** What is drawn, from the address: a version, the release it is compared with, and the selected item. */
function useShown(currentPath: string, page: AppPage) {
  const [query, put] = useQueryPart(currentPath, page.go);
  const last = page.detail.current_release?.number;
  const version = numberIn(query.get("version")) ?? NEWEST;
  const compare = (last && query.get("compare")) || "";
  const as: "list" | "drawing" = query.get("as") === "list" ? "list" : "drawing";
  return { version, compare, against: compare || String(beforeOf(version, last)), show: query.get("show") ?? undefined, last, put, as };
}

type Shown = ReturnType<typeof useShown>;

interface ToolsProps {
  app: string;
  shown: Shown;
  phone: boolean;
  /** Whether it has so many items that some are drawn together, and whether all are shown. */
  many: boolean;
  every: boolean;
  onEvery: (on: boolean) => void;
}

function Tools({ app, shown: { version, compare, against, last, put, as }, phone, many, every, onEvery }: ToolsProps) {
  const releases = useNewestReleases(app, OFFERED, last !== undefined).data?.items ?? [];
  return (
    <div className="flex flex-wrap items-center gap-2">
      {!phone && <ShowAs label="Show the flow as" value={as} onChange={(v) => put({ as: v === "list" ? "list" : "" })} options={[{ value: "drawing", label: "Drawing" }, { value: "list", label: "List" }]} />}
      <ReleaseSelect value={version} releases={releases} onChange={(v) => put({ version: v === NEWEST ? "" : v, compare: "", show: "" })} />
      {against && <Button type="button" variant="outline" aria-pressed={compare !== ""} className={cn(compare && "border-primary bg-selected text-link")} onClick={() => put({ compare: compare ? "" : against })}>Show changes since release {against}</Button>}
      {many && as === "drawing" && !phone && <Button type="button" variant="outline" aria-pressed={every} className={cn(every && "border-primary bg-selected text-link")} onClick={() => onEvery(!every)}>Show every item</Button>}
    </div>
  );
}

const NoParts = ({ page: { id, go, mayEdit } }: { page: AppPage }) => (
  <Say icon={Package} title="No parts yet" actions={mayEdit && <Button type="button" onClick={() => go(pageOf(id, "parts"))}>Go to Parts</Button>}>
    {mayEdit ? "Add automations, sites and database tables under Parts. This page then shows how they work together." : "This page shows how the parts work together after the owner adds them."}
  </Say>
);

interface BodyProps {
  data: AppDiagram;
  page: AppPage;
  shown: Shown;
  phone: boolean;
  every: boolean;
  room: number;
}

/** The panel of the selected item, beside the drawing or over the page. */
function Panel({ beside, doing, item, flow }: { beside: boolean; doing: ItemDoing; item: Item; flow: AppFlow }) {
  if (beside) return <aside aria-label="Details" className="sticky top-3 max-h-[calc(100dvh-2rem)] overflow-y-auto rounded-lg border bg-card px-4 pt-3.5 pb-5"><ItemSide item={item} flow={flow} {...doing} /></aside>;
  return <Sheet open kind="side" startAt="title" title={item.name} onClose={() => doing.onSelect(undefined)}><ItemFacts item={item} flow={flow} {...doing} /></Sheet>;
}

/** The drawing or the list, and the panel of the selected item. */
function Body({ data, page, shown: { show, put, as }, phone, every, room }: BodyProps) {
  const whole = useMemo(() => flowOf(data, page.detail.parts), [data, page.detail.parts]);
  const drawn = useMemo(() => (every ? whole : condensed(whole, (f) => layOut(f, room).width <= room)), [every, whole, room]);
  const doing: ItemDoing = { pathOf: (id) => nodePath(id, data, page.admin), go: page.go, onSelect: (id) => put({ show: id ?? "" }) };
  if (phone || as === "list") return <FlowList flow={whole} {...doing} />;
  const selected = standsFor(drawn, show);
  const item = drawn.items.find((i) => i.id === selected);
  // An item that is drawn as part of another one still has its own details.
  const facts = item && (whole.items.find((i) => i.id === show) ?? item);
  const beside = room >= BESIDE;
  const split = beside && facts !== undefined;
  return (
    <div className={cn("grid items-start gap-5", split ? "grid-cols-[minmax(0,1fr)_19rem]" : "grid-cols-[minmax(0,1fr)]")}>
      <Drawing flow={drawn} room={room - 8 - (split ? PANEL : 0)} label={`Flow of ${page.detail.application.name}`} selected={selected} onSelect={doing.onSelect} />
      {facts && <Panel beside={beside} doing={doing} item={facts} flow={whole} />}
    </div>
  );
}

interface MainProps {
  asked: ReturnType<typeof useAppDiagram>;
  body: Omit<BodyProps, "data">;
}

function Main({ asked: { data, isError, refetch }, body }: MainProps) {
  if (data) return <Body data={data} {...body} />;
  if (isError) return <NotLoaded what="The flow" still="The application is not affected." onRetry={() => void refetch()} />;
  return <Loading label="Loading the flow"><FlowShape /></Loading>;
}

/** The newest versions have the problems that the page itself knows, so they are there at once. */
const problemsOf = (data: AppDiagram | undefined, version: string, { detail }: AppPage) => data?.findings ?? (version === NEWEST ? detail.findings : undefined) ?? [];

/** How the parts of the application work together, from left to right (#3374, #3630). */
export function FlowTab({ currentPath, ...page }: AppPage & { currentPath: string }) {
  const box = useRef<HTMLDivElement>(null);
  const room = useElementWidth(box, BESIDE);
  const phone = useIsMobile();
  const shown = useShown(currentPath, page);
  const [every, setEvery] = useState(false);
  const { id, detail } = page;
  const asked = useAppDiagram(id, shown.version, shown.compare || undefined);
  if (detail.parts.length === 0) return <NoParts page={page} />;
  const { data } = asked;
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <Problems findings={problemsOf(data, shown.version, page)} onShow={phone ? undefined : (node) => shown.put({ show: node, as: "" })} onOpen={page.go} />
      {detail.application.description && <p className="max-w-[80ch] wrap-anywhere">{detail.application.description}</p>}
      <Tools app={id} shown={shown} phone={phone} many={(data?.nodes.length ?? 0) > MANY} every={every} onEvery={setEvery} />
      {data?.compared_with && <p role="status">{sayDifferent(data)}</p>}
      <Main asked={asked} body={{ page, shown, phone, every, room }} />
    </div>
  );
}
