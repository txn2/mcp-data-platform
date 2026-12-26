import { useMemo } from "react";

import { useNetwork, type WebAnswer } from "@/api/portal/hooks/knowledgeWeb";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { NOTHING, readView, viewPath, type GraphView } from "./address";
import type { Layout } from "./layout";
import { connect, neighbors, networkOf, reach, topicsIn, type Connection, type Network, type Topic } from "./network";
import { useLayout } from "./useLayout";

/** The same answer stays the same network, also when the tab is opened again. */
const known = new WeakMap<WebAnswer, Network>();
function ofAnswer(answer: WebAnswer): Network {
  const net = known.get(answer) ?? networkOf(answer);
  known.set(answer, net);
  return net;
}

/** An item of the address that the network does not have. */
const missingIn = (net: Network, { around, item, from, to }: GraphView) => [around, item, from, to].find((ref) => ref && !net.at.has(ref)) ?? "";

const isNotFound = (error: unknown) => (error as { status?: number } | null)?.status === 404;

/** The network. Where it lacks an item that the address asks for, the server is asked for the one around it. */
function useAsked(view: GraphView) {
  const first = useNetwork("");
  const usual = first.data && ofAnswer(first.data);
  const missing = usual ? missingIn(usual, view) : "";
  const second = useNetwork(missing, missing !== "");
  const [asked, data] = missing ? [second, second.data] : [first, first.data];
  const net = data && ofAnswer(data);
  const gone = missing !== "" && (isNotFound(second.error) || (net !== undefined && missingIn(net, view) !== ""));
  return { net: gone ? undefined : net, gone, failed: asked.isError && !gone, again: () => void asked.refetch() };
}

export interface Chosen {
  item: number;
  center: number;
  topic: number;
  connection: Connection | null;
  /** The items that are brought forward, and their links; null for all. */
  lit: ReadonlySet<number> | null;
  litLinks: ReadonlySet<number> | null;
}

const ALL: Chosen = { item: -1, center: -1, topic: -1, connection: null, lit: null, litLinks: null };

const NO_LINKS: ReadonlySet<number> = new Set();

function chosenItem(net: Network, view: GraphView, item: number): Chosen {
  const center = net.at.get(view.around) ?? -1;
  if (item < 0 || item === center) return { ...ALL, item, center };
  return { ...ALL, item, center, lit: neighbors(net, item), litLinks: new Set(net.beside[item]) };
}

const innerLinks = ({ pairs }: Network, items: ReadonlySet<number>) => new Set(pairs.flatMap(([a, b], i) => (items.has(a) && items.has(b) ? [i] : [])));

/** The items that need a look: pages without links, and what was deleted. */
export const toCheck = (net: Network, check: GraphView["check"]) => net.byLinks.filter((i) => (check === "deleted" ? net.items[i]!.state === "deleted" : net.items[i]!.links === 0));

/** The connection that is asked for, unless its ends are being changed. */
function asConnection(net: Network, { connect: changing, from, to }: GraphView): Connection | null {
  const [a, b] = [net.at.get(from), net.at.get(to)];
  return changing || a === undefined || b === undefined || a === b ? null : connect(net, a, b);
}

function chosenTopic(net: Network, topics: Topic[], view: GraphView): Chosen | undefined {
  const of = net.at.get(view.topic);
  const topic = topics.find((t) => t.key === view.topic || (of !== undefined && t.items.includes(of)));
  if (!topic) return undefined;
  const lit = new Set(topic.items);
  return { ...ALL, topic: topic.id, lit, litLinks: innerLinks(net, lit) };
}

/** What the address selects in the network. */
export function choose(net: Network, topics: Topic[], view: GraphView): Chosen {
  const connection = asConnection(net, view);
  if (connection) return { ...ALL, connection, lit: new Set(connection.items), litLinks: new Set(connection.links) };
  if (view.item || view.around) return chosenItem(net, view, net.at.get(view.item) ?? -1);
  if (view.topic) return chosenTopic(net, topics, view) ?? ALL;
  return view.check ? { ...ALL, lit: new Set(toCheck(net, view.check)), litLinks: NO_LINKS } : ALL;
}

/** What a press on the page does. */
function actions(view: GraphView, net: Network, topics: Topic[], onNavigate: KnowledgePageProps["onNavigate"]) {
  const go = (next: Partial<GraphView>, replace = false) => onNavigate(viewPath({ ...view, ...next }), { replace });
  const without = (kind: string) => view.off.filter((k) => k !== kind);
  const refOf = (i: number) => net.items[i]!.ref;
  /** Shows only the links of one item. */
  const around = (i: number, steps = 1) => go({ ...NOTHING, view: "network", item: refOf(i), around: refOf(i), steps, off: without(net.items[i]!.kind) });
  return {
    go,
    around,
    /** Selects an item, and shows its type if that was hidden. */
    pick: (i: number) => {
      const off = without(net.items[i]!.kind);
      const center = net.at.get(view.around);
      if (center === undefined) return go({ ...NOTHING, item: refOf(i), off }, true);
      return reach(net, center, view.steps, new Set(off)).far.has(i) ? go({ item: refOf(i), off }, true) : around(i, view.steps);
    },
    pickTopic: (id: number) => go({ ...NOTHING, view: view.view === "table" ? "network" : view.view, topic: topics[id]!.key }, true),
    clear: () => go(view.around ? { item: "" } : NOTHING, true),
    close: () => go(NOTHING, true),
    check: (check: GraphView["check"]) => go({ ...NOTHING, view: view.view === "table" ? "network" : view.view, check }, true),
    /** Looks for the connection between two items, as soon as both are chosen. */
    connect: (from: string, to: string) => {
      const found = from !== "" && to !== "" && from !== to;
      go({ ...NOTHING, connect: !found, from, to, ...(found && { off: [], view: view.view === "table" ? "network" : view.view }) }, true);
    },
    toggle: (kind: string) => go({ off: view.off.includes(kind) ? without(kind) : [...view.off, kind] }, true),
  };
}

export type Actions = ReturnType<typeof actions>;

export interface Graph extends Chosen {
  view: GraphView;
  net: Network;
  layout: Layout;
  topics: Topic[];
  act: Actions;
}

/** The page's state: what the address asks for, and the network once it is there. */
export function useGraph({ currentPath, onNavigate }: KnowledgePageProps): { graph?: Graph; view: GraphView; empty: boolean; gone: boolean; failed: boolean; again: () => void } {
  const view = useMemo(() => readView(currentPath), [currentPath]);
  const { net, ...state } = useAsked(view);
  const { laid, stopped } = useLayout(net);
  const base = useMemo(() => laid && { ...laid, topics: topicsIn(laid.net, laid.layout) }, [laid]);
  const graph = useMemo(() => base && { ...base, view, ...choose(base.net, base.topics, view), act: actions(view, base.net, base.topics, onNavigate) }, [base, view, onNavigate]);
  return { ...state, failed: state.failed || stopped, view, graph, empty: net?.items.length === 0 };
}
