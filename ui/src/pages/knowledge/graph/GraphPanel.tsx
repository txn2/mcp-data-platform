import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Note } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { plural, sayNumber } from "@/lib/values";
import type { Navigate } from "../parts/KnowledgeFrame";
import { pathOf } from "../parts/targets";
import { ConnectForm, ConnectionPanel } from "./GraphConnect";
import { linkWords, wordsOf } from "./kinds";
import { Mark } from "./Mark";
import { besideTopic, countKinds, type Topic } from "./network";
import { Head, ItemRows, Part, sayLinks, TopicRow } from "./GraphRows";
import { toCheck, type Graph } from "./useGraph";

/** The links of an item by what they are called, seen from it. */
function linkGroups({ net }: Graph, item: number): [title: string, items: number[]][] {
  const groups = new Map<string, Set<number>>();
  for (const link of net.beside[item]!) {
    const [from, to] = net.pairs[link]!;
    const out = from === item;
    for (const { list } of linkWords(net.links[link]!.how)) {
      const title = list[out ? 0 : 1];
      groups.set(title, (groups.get(title) ?? new Set()).add(out ? to : from));
    }
  }
  return [...groups].map(([title, items]) => [title, [...items].sort((a, b) => net.items[b]!.links - net.items[a]!.links || a - b)]);
}

const quiet = "text-muted-foreground";

/** What cannot be seen in the drawing. */
function ItemNotes({ graph: { net }, item }: { graph: Graph; item: number }) {
  const { kind, state, links, hidden = 0 } = net.items[item]!;
  const one = wordsOf(kind).one.toLowerCase();
  return (
    <>
      {state === "deleted" && <p className="mt-2 text-destructive">This {one} was deleted. {plural(links, "item still links", "items still link")} to it.</p>}
      {state === "unknown" && <p className={`mt-2 ${quiet}`}>This {one} is not in the catalog.</p>}
      {links === 0 && hidden === 0 && <p className={`mt-3 ${quiet}`}>This {one} has no links. To link it, mention another item in its text, or mention it on another page.</p>}
      {hidden > 0 && <p className={`mt-3 ${quiet}`}>{plural(hidden, "more item is", "more items are")} linked with it. You do not have access to {hidden === 1 ? "it" : "them"}.</p>}
    </>
  );
}

function ItemPanel({ graph, onNavigate }: { graph: Graph; onNavigate: Navigate }) {
  const { net, item, center, topics, layout, act } = graph;
  const { ref, kind, name, state, links } = net.items[item]!;
  const topic = topics[layout.of[item]!];
  const path = state === "deleted" ? null : pathOf(ref);
  const { one } = wordsOf(kind);
  return (
    <>
      <Head title={name} onClose={act.close} />
      <p className={`mt-1 flex items-center gap-1.5 ${quiet}`}><Mark kind={kind} /><span className="min-w-0 wrap-anywhere">{one}{topic && !topic.small && topic.key !== ref && ` in ${topic.name}`}</span></p>
      <div className="mt-3 flex flex-wrap gap-2">
        {path && <Button asChild><a href={inBase(path)} onClick={openHere(() => onNavigate(path))}>Open {one.toLowerCase()}</a></Button>}
        {links > 0 && item !== center && <Button type="button" variant="outline" onClick={() => act.around(item)}>Show only links of this item</Button>}
        {links > 0 && <Button type="button" variant="outline" onClick={() => act.connect(ref, "")}>Find a connection</Button>}
      </div>
      <ItemNotes graph={graph} item={item} />
      {linkGroups(graph, item).map(([title, items]) => <Part key={title} title={title} count={items.length}><ItemRows graph={graph} items={items} /></Part>)}
    </>
  );
}

const NEAR = 6;

function TopicPanel({ graph, topic }: { graph: Graph; topic: Topic }) {
  const { net, layout, topics, act } = graph;
  const kinds = countKinds(topic.items.map((i) => net.items[i]!)).map(({ kind, count }) => plural(count, wordsOf(kind).one.toLowerCase(), wordsOf(kind).many.toLowerCase()));
  const near = besideTopic(net, layout.of, topic.id).filter(([t]) => topics[t]).slice(0, NEAR);
  return (
    <>
      <Head title={topic.name} onClose={act.close} />
      <p className={`mt-1 ${quiet}`}>{plural(topic.items.length, "item")} {topic.small ? "in groups of two or three without other links" : "that mostly link to each other"}: {kinds.join(", ")}.</p>
      <Part title="Most linked in this topic"><ItemRows graph={graph} items={topic.items} end={sayLinks(graph)} /></Part>
      {near.length > 0 && <Part title="Linked topics">{near.map(([t, links]) => <TopicRow key={t} graph={graph} topic={topics[t]!} end={plural(links, "link")} part={links / near[0]![1]} />)}</Part>}
    </>
  );
}

const CHECKS = {
  unlinked: { row: "Pages without links", none: "All pages have links.", about: "These pages are not linked to other items. To add a link, mention another item in the text or mention the page on another page." },
  deleted: { row: "Deleted items that are still linked", none: "No links to deleted items.", about: "Pages and automations still link to these items. Open the linking item to change the link." },
};

function CheckPanel({ graph, check }: { graph: Graph; check: keyof typeof CHECKS }) {
  const items = toCheck(graph.net, check);
  const { row, none, about } = CHECKS[check];
  return (
    <>
      <Head title={row} onClose={graph.act.close} />
      <p className={`mt-1 mb-2 ${quiet}`}>{items.length ? about : none}</p>
      <ItemRows graph={graph} items={items} first={20} end={check === "deleted" ? sayLinks(graph) : undefined} />
    </>
  );
}

const ABOUT = {
  network: "Items with more links are larger. Items that link to each other are close together.",
  type: "One column for each type, one row for each topic. Items with more links are larger.",
  table: "All items. Select one to see its links.",
};
const MOST_LINKED = 5;

function Overview({ graph }: { graph: Graph }) {
  const { net, topics, view, act } = graph;
  const largest = Math.max(1, ...topics.map((t) => t.items.length));
  const checks = (Object.keys(CHECKS) as (keyof typeof CHECKS)[]).map((check) => ({ check, count: toCheck(net, check).length })).filter((c) => c.count > 0);
  return (
    <>
      <Head title={`${plural(net.items.length, "item")}, ${plural(net.links.length, "link")}`} />
      <p className={`mt-1 ${quiet}`}>{ABOUT[view.view]}</p>
      {net.cut && <Note className="mt-3" title="Not all items are shown.">There are more items than the graph shows. The ones with the most links are shown.</Note>}
      {topics.length > 0 && (
        <Part title="Topics">
          <p className={`mb-1 ${quiet}`}>Groups of items that mostly link to each other.</p>
          {topics.map((t) => <TopicRow key={t.id} graph={graph} topic={t} end={sayNumber(t.items.length)} part={t.items.length / largest} />)}
        </Part>
      )}
      {topics.length > 0 && <Part title="Most linked items"><ItemRows graph={graph} items={net.byLinks.slice(0, MOST_LINKED).filter((i) => net.items[i]!.links > 0)} end={sayLinks(graph)} /></Part>}
      {checks.length > 0 && (
        <Part title="Needs attention">
          {checks.map(({ check, count }) => (
            <Button key={check} type="button" variant="ghost" className="-mx-2 h-auto min-h-control w-[calc(100%+1rem)] justify-between gap-2 px-2 py-1 text-left font-normal whitespace-normal md:min-h-8" onClick={() => act.check(check)}>
              {CHECKS[check].row}<span className="shrink-0 text-xs text-muted-foreground">{sayNumber(count)}</span>
            </Button>
          ))}
        </Part>
      )}
    </>
  );
}

/** Whether the panel is about something the reader selected. */
export const isPicked = ({ item, topic, connection, view }: Graph) => item >= 0 || topic >= 0 || connection !== null || view.connect || view.from !== "" || view.to !== "" || view.check !== "";

function sayPicked({ net, topics, item, topic, connection }: Graph): string {
  if (item >= 0) return `${net.items[item]!.name} is selected. It has ${plural(net.items[item]!.links, "link")}.`;
  if (connection) return `Connection found, in ${plural(connection.links.length, "step")}.`;
  return topic >= 0 ? `${topics[topic]!.name} is selected. It has ${plural(topics[topic]!.items.length, "item")}.` : "";
}

/** Beside the drawing: what is selected, or what the network holds. */
export function GraphPanel({ graph, onNavigate }: { graph: Graph; onNavigate: Navigate }) {
  const { view, item, topic, connection, topics } = graph;
  const panel = (): ReactNode => {
    if (connection) return <ConnectionPanel graph={graph} connection={connection} />;
    if (view.connect || view.from || view.to) return <ConnectForm graph={graph} />;
    if (item >= 0) return <ItemPanel key={item} graph={graph} onNavigate={onNavigate} />;
    if (topic >= 0) return <TopicPanel key={topic} graph={graph} topic={topics[topic]!} />;
    return view.check ? <CheckPanel key={view.check} graph={graph} check={view.check} /> : <Overview graph={graph} />;
  };
  return (
    <>
      <p role="status" className="sr-only">{sayPicked(graph)}</p>
      {panel()}
    </>
  );
}
