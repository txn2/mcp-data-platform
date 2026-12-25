import type { ReactNode } from "react";
import { Link2, Plus, SearchX, Tag, Waypoints, type LucideIcon } from "lucide-react";

import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Diagram, type DiagramProps } from "@/components/ui/diagram";
import { NotLoaded, Note, Say } from "@/components/ui/say";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { NEW_PAGE, PAGES_PATH } from "../pages/address";
import { KnowledgeFrame, type KnowledgePageProps, type Navigate } from "../parts/KnowledgeFrame";
import { KINDS, OTHER } from "../parts/refKinds";
import { pathOf } from "../parts/targets";
import { viewPath } from "./address";
import { narrowed, saySteps } from "./drawn";
import { GraphControls } from "./GraphControls";
import { GraphFacts, Reaches } from "./GraphFacts";
import { useGraph, type Graph } from "./useGraph";

const WORDS: DiagramProps["words"] = { from: "What refers to it", to: "What it refers to", start: "Nothing refers to it.", end: "It refers to nothing." };
const LINES = "An arrow points to what an item refers to, reads or makes.";

const Instead = ({ children, ...say }: { icon: LucideIcon; title: string; actions?: ReactNode; children?: ReactNode }) => <Card className="px-5 py-0"><Say {...say}>{children}</Say></Card>;

const named = (name: string | undefined, instead: string) => (name ? `“${name}”` : instead);

/** Nothing leads from the one to the other, as far as was looked. */
function NotConnected({ graph: { middle, end, data, go } }: { graph: Graph }) {
  const [title, text] = data?.cut
    ? ["No way was found between these two", "The search stopped after ten steps, so they may be connected further away."]
    : ["These two are not connected", `Nothing leads from ${named(middle?.name, "the first")} to ${named(end?.name, "the second")}, through any number of steps.`];
  return (
    <Instead icon={Waypoints} title={title} actions={<Button type="button" onClick={() => go({ show: "around", to: "" })}>Show what is around the first</Button>}>
      {text} Connections through items you cannot open are not shown.
    </Instead>
  );
}

/** Why there is no drawing of a way. */
function noWay(graph: Graph): ReactNode {
  const { view, middle, found } = graph;
  if (!view.around) return <Instead icon={Waypoints} title="Where should the way start?">Choose an item above to see how the two are connected.</Instead>;
  if (!view.to) return <Instead icon={Waypoints} title={`Where should the way from ${named(middle?.name, "here")} lead?`}>Choose a second item above to see how the two are connected.</Instead>;
  if (view.around === view.to) return <Instead icon={Waypoints} title="Both ends are the same">Choose something else for one of them.</Instead>;
  return found === false && <NotConnected graph={graph} />;
}

/** The kinds that would be seen here are switched off. */
function KindsOff({ graph: { view, data, facts, go } }: { graph: Graph }) {
  const hidden = narrowed(data!, view.only).length - facts.nodes.length;
  const kinds = view.off.map((k) => (KINDS[k] ?? OTHER).many).join(", ");
  return <Instead icon={Waypoints} title="The kinds you would see here are off" actions={<Button type="button" onClick={() => go({ off: [] })}>Show all kinds</Button>}>{kinds} are switched off. {plural(hidden, "item is", "items are")} hidden by this choice.</Instead>;
}

function Nothing({ graph, writes, onNavigate }: { graph: Graph; writes: boolean; onNavigate: Navigate }) {
  const { view, data, go } = graph;
  if (data!.nodes.length === 0 && !view.tag) {
    return (
      <Instead icon={Waypoints} title="There is nothing to connect yet" actions={writes && <Button type="button" onClick={() => onNavigate(NEW_PAGE)}><Plus aria-hidden />Write the first page</Button>}>
        {writes ? "Write the first page. Link to a table, an asset or another page in its text, and a line appears here." : "When a page links to a table, an asset or another page in its text, a line appears here."}
      </Instead>
    );
  }
  if (data!.nodes.length === 0) return <Instead icon={Tag} title={`Nothing has the tag “${view.tag}”`} actions={<Button type="button" onClick={() => go({ tag: "" })}>Show all tags</Button>} />;
  if (view.only && narrowed(data!, view.only).length === 0) return <Instead icon={Waypoints} title={view.only === "deleted" ? "Nothing here was deleted" : "Everything here is connected with something"} actions={<Button type="button" onClick={() => go({ only: "" })}>Show everything</Button>} />;
  return <KindsOff graph={graph} />;
}

/** What stands in the place of the drawing, or null where there is one. */
function insteadOf(graph: Graph, writes: boolean, onNavigate: Navigate): ReactNode {
  const { view, load, data, facts } = graph;
  if (view.show === "around" && !view.around) return <Instead icon={Waypoints} title="Choose something to start with">The selected item is in the middle. Items that link to it are on the left. Items it links to are on the right.</Instead>;
  if (view.show === "way") {
    const none = noWay(graph);
    if (none) return none;
  }
  if (load === "gone") return <Instead icon={SearchX} title="This item is not here" actions={<Button type="button" onClick={() => graph.go({ show: "all", around: "", to: "" })}>Show everything</Button>}>It was deleted, or you do not have access to it. Choose another one above.</Instead>;
  if (load === "failed") return <Card className="px-5 py-0"><NotLoaded what="The graph" still="The pages themselves are right." onRetry={graph.again} /></Card>;
  if (data && facts.nodes.length === 0) return <Nothing graph={graph} writes={writes} onNavigate={onNavigate} />;
  return null;
}

const ONLY = { alone: "Not connected to anything", deleted: "Deleted items and the items that still link to them" };

function titleOf({ view, data, facts, middle }: Graph): string {
  if (view.show === "way") return "Shortest path";
  // While the next answer is on its way, the name stays with what is drawn.
  if (view.show === "around") return `Around ${named((data?.nodes.find((n) => n.step === 0) ?? middle)?.name, "this item")}`;
  if (view.only && facts.nodes.length) return ONLY[view.only];
  return view.tag ? `Everything with the tag “${view.tag}”` : "Everything";
}

function Steps({ answer }: { answer: NonNullable<Graph["data"]> }) {
  const steps = saySteps(answer);
  return (
    <Card className="grid grid-cols-[minmax(0,1fr)] gap-1.5 p-3.5">
      <h3 className="font-semibold">{steps.length === 1 ? "They are connected directly" : `${plural(steps.length, "step")}, shortest path`}</h3>
      <ol className="list-decimal pl-5 wrap-anywhere">{steps.map((s) => <li key={s}>{s}</li>)}</ol>
    </Card>
  );
}

/** More is there than is drawn, or than this reader may see. */
function Left({ graph: { view, data, middle } }: { graph: Graph }) {
  if (view.show === "way" || !data) return null;
  return (
    <>
      {data.cut && <Note title="Not everything is drawn.">{view.show === "all" ? "This shows 1,500 items. Choose a tag to see all that belongs to it, or put one item in the middle." : "There are more than 1,500 items within these steps. Choose fewer steps to see all of them."}</Note>}
      {view.show === "around" && middle && middle.hidden > 0 && <p className="text-muted-foreground">{plural(middle.hidden, "more item is", "more items are")} connected with “{middle.name}”. You do not have access to {middle.hidden === 1 ? "it, so it is" : "them, so they are"} not shown.</p>}
    </>
  );
}

function Drawing({ graph, writes, onNavigate }: { graph: Graph; writes: boolean; onNavigate: Navigate }) {
  const { view, data, facts, heads, load, nodeOf, center, go } = graph;
  const isMiddle = (ref: string) => view.show === "around" && ref === view.around;
  return (
    <>
      {view.show === "way" && data && <Steps answer={data} />}
      <Diagram
        title={titleOf(graph)}
        data={facts}
        heads={heads}
        words={WORDS}
        lines={LINES}
        none="Nothing to show."
        loading={load === "loading"}
        start={view.item || undefined}
        onChoose={graph.pick}
        canOpen={(n) => nodeOf(n.id)?.state !== "deleted" && pathOf(n.id) !== null}
        onOpen={(n) => onNavigate(pathOf(n.id)!)}
        facts={(n) => { const node = nodeOf(n.id); return node && <GraphFacts node={node} writes={writes} />; }}
        reaches={(n) => <Reaches reference={n.id} />}
        actions={(n) => <>
          {!isMiddle(n.id) && <Button type="button" variant="outline" onClick={() => center({ ref: n.id, name: n.name })}>Put it in the middle</Button>}
          {!n.change && <Button type="button" variant="outline" onClick={() => go({ show: "way", around: n.id, to: "", off: [], only: "" })}>Find the way from here…</Button>}
        </>}
      />
    </>
  );
}

/** How pages, tables, assets and automations belong together (#3335). */
export function GraphPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const graph = useGraph({ currentPath, onNavigate });
  const writes = usePortalAccess().knowledge === "write";
  const { view } = graph;
  return (
    <KnowledgeFrame tab="pages" onNavigate={onNavigate}>
      <PageHeader within crumbs={[{ label: "List of pages", onOpen: () => onNavigate(PAGES_PATH) }]} title="How it is connected" actions={<Button type="button" variant="outline" onClick={() => copyLink(inBase(viewPath(view)))}><Link2 aria-hidden />Copy link to this view</Button>} />
      <GraphControls graph={graph} />
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3" aria-busy={graph.old || undefined}>
        <Left graph={graph} />
        {insteadOf(graph, writes, onNavigate) ?? <Drawing graph={graph} writes={writes} onNavigate={onNavigate} />}
      </div>
    </KnowledgeFrame>
  );
}
