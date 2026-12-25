import * as React from "react";
import { X } from "lucide-react";

import { CHANGE_WORDS, reach, type DiagramFacts, type DiagramNode } from "@/lib/diagram";
import type { DiagramState } from "@/lib/diagramState";
import { Button, IconButton } from "./button";
import { aboutNode, type DiagramWords } from "./diagram-drawing";
import { Status } from "./status";

/** What a page adds to a diagram, and where its things lead. */
export interface DiagramLinks {
  /** Opens the page of one thing. Say false for one that has none. */
  onOpen?: (node: DiagramNode) => void;
  canOpen?: (node: DiagramNode) => boolean;
  /** More of what is known about one thing. */
  facts?: (node: DiagramNode) => React.ReactNode;
  /** More to do with it, beside Open. */
  actions?: (node: DiagramNode) => React.ReactNode;
  /** How much is before and after one, where more is known than is drawn. */
  reaches?: (node: DiagramNode) => React.ReactNode;
  /** Everything that is known, when only a part of it is drawn. Links are listed from
   * here, and those that are not drawn say so. */
  known?: DiagramFacts;
  /** Shows a thing that is not drawn. */
  onElsewhere?: (node: DiagramNode) => void;
}

/** One thing that another is linked to, with the reason. */
export interface Neighbor {
  node: DiagramNode;
  why: string;
  drawn: boolean;
  /** Pressing it leads somewhere: to its place here, or where the page shows it. */
  goes: boolean;
}

export function neighborsOf(id: string, side: "from" | "to", state: DiagramState, words: DiagramWords, { known = state.facts, onElsewhere }: DiagramLinks): Neighbor[] {
  const other = side === "from" ? "to" : "from";
  return known.edges
    .filter((e) => e[other] === id)
    .flatMap((e) => {
      const drawn = state.byId.get(e[side]);
      const node = drawn ?? known.nodes.find((n) => n.id === e[side]);
      const why = [e.why ?? (e.starts ? "starts it" : ""), e.weight && `${e.weight.toLocaleString("en-US")} ${words.unit}`].filter(Boolean).join(", ");
      return node ? [{ node, why, drawn: drawn !== undefined, goes: Boolean(drawn ?? onElsewhere) }] : [];
    });
}

const FIRST = 6;

function Links({ title, links, nothing, onGo }: { title: string; links: Neighbor[]; nothing: string; onGo: (to: Neighbor) => void }) {
  const [all, setAll] = React.useState(false);
  return (
    <div className="min-w-0">
      <h4 className="text-xs font-semibold">{title} <span className="font-normal text-muted-foreground">{links.length}</span></h4>
      {links.length === 0 && <p className="text-xs text-muted-foreground">{nothing}</p>}
      <ul>
        {(all ? links : links.slice(0, FIRST)).map((l, i) => {
          const Icon = l.node.icon;
          const name = <><Icon aria-hidden className="mt-0.5 size-3.5 shrink-0" /><span className="min-w-0">{l.node.name}</span></>;
          return (
            <li key={`${l.node.id} ${i}`} className="py-0.5">
              {l.goes ? <Button variant="link" wrap className="min-w-11 items-start justify-start px-1 py-0.5 no-underline hover:underline max-md:-mb-3 md:min-h-6.5" onClick={() => onGo(l)}>{name}</Button> : <span className="flex gap-1.5 px-1 py-0.5 wrap-anywhere">{name}</span>}{" "}
              {(l.why || !l.drawn) && <span className="block pl-6.5 text-xs break-words text-muted-foreground">{[l.why, !l.drawn && "not drawn here"].filter(Boolean).join(", ")}</span>}
            </li>
          );
        })}
      </ul>
      {!all && links.length > FIRST && <Button variant="link" className="px-1" onClick={() => setAll(true)}>Show all {links.length}</Button>}
    </div>
  );
}

function Change({ change }: { change: NonNullable<DiagramNode["change"]> }) {
  return <><b className="font-semibold">{CHANGE_WORDS[change.mark]}</b>{change.note && `: ${change.note}`}</>;
}

/** How one stands, and how it differs, as the panel and the table say it. */
export function Standing({ node }: { node: DiagramNode }) {
  return (
    <>
      {node.change && <p><Change change={node.change} /></p>}
      {node.status && <p><Status word={node.status.word} why={node.status.why} /></p>}
    </>
  );
}

function Actions({ node, links }: { node: DiagramNode; links: DiagramLinks }) {
  const more = links.actions?.(node);
  const opens = links.onOpen && (links.canOpen?.(node) ?? true);
  if (!opens && !more) return null;
  return (
    <div className="flex flex-wrap gap-2">
      {opens && <Button variant="outline" onClick={() => links.onOpen?.(node)}>Open {node.kind.toLowerCase()}</Button>}
      {more}
    </div>
  );
}

/** What is known about the chosen one: what is next to it on both sides, and why. */
export function DiagramPanel({ node, state, words, links }: { node: DiagramNode; state: DiagramState; words: DiagramWords; links: DiagramLinks }) {
  const known = links.known ?? state.facts;
  const { before, after } = React.useMemo(() => reach(known.edges, node.id), [known, node.id]);
  const go = (to: Neighbor) => (to.drawn ? state.goTo(to.node.id) : links.onElsewhere?.(to.node));
  const nothing = (text: string) => (node.hidden ? "No items you can open." : text);
  return (
    <aside aria-label={`About ${node.name}`} className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-2.5 rounded-lg border bg-card p-3">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <h3 tabIndex={-1} data-spot="about" className="text-base font-semibold break-words outline-none">{node.name}</h3>
          <p className="text-xs break-words text-muted-foreground">{aboutNode(node)}</p>
        </div>
        <IconButton label="Close" onClick={state.letGo}><X aria-hidden /></IconButton>
      </div>
      <Standing node={node} />
      {links.facts?.(node)}
      <div className="grid min-w-0 gap-2.5 md:@max-5xl:grid-cols-2">
        <Links key={`from ${node.id}`} title={words.from} links={neighborsOf(node.id, "from", state, words, links)} nothing={nothing(words.start)} onGo={go} />
        <Links key={`to ${node.id}`} title={words.to} links={neighborsOf(node.id, "to", state, words, links)} nothing={nothing(words.end)} onGo={go} />
      </div>
      {links.reaches?.(node)}
      {!links.reaches && before.size + after.size > 0 && <p className="text-xs text-muted-foreground">Through any number of steps: {before.size.toLocaleString("en-US")} before it, {after.size.toLocaleString("en-US")} after it.</p>}
      <Actions node={node} links={links} />
    </aside>
  );
}
