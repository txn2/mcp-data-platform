import * as React from "react";

import type { DiagramNode } from "@/lib/diagram";
import type { DiagramState } from "@/lib/diagramState";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { aboutNode, Marked, type DiagramWords } from "./diagram-drawing";
import { neighborsOf, Standing, type DiagramLinks, type Neighbor } from "./diagram-panel";

const FIRST = 3;

function Names({ links, nothing, onGo }: { links: Neighbor[]; nothing: string; onGo: (to: Neighbor) => void }) {
  const [all, setAll] = React.useState(false);
  const fourth = React.useRef<HTMLSpanElement>(null);
  // The button that showed the rest is gone, so the cursor goes to the first of them.
  React.useEffect(() => { if (all) fourth.current?.querySelector("button")?.focus(); }, [all]);
  if (links.length === 0) return <span className="text-xs text-muted-foreground">{nothing}</span>;
  return (
    <span className="flex flex-wrap gap-x-1.5">
      {(all ? links : links.slice(0, FIRST)).map((l, i) => (
        <span key={`${l.node.id} ${i}`} ref={i === FIRST ? fourth : undefined} className="inline-flex max-w-full flex-wrap items-center gap-x-0.5">
          {l.goes ? <Button variant="link" wrap className="min-w-11 px-1 py-0.5 no-underline hover:underline md:min-h-6.5 md:min-w-0" onClick={() => onGo(l)}>{l.node.name}</Button> : <span className="px-1">{l.node.name}</span>}{" "}
          {(l.why || !l.drawn) && <span className="text-xs text-muted-foreground">{[l.why, !l.drawn && "not in this list"].filter(Boolean).join(", ")}</span>}
        </span>
      ))}
      {!all && links.length > FIRST && <Button variant="link" className="px-1 md:h-6.5" onClick={() => setAll(true)}>and {links.length - FIRST} more</Button>}
    </span>
  );
}

const cell = "border-t px-2 py-1.75 text-left align-top font-normal wrap-anywhere max-md:block max-md:border-0 max-md:px-1 max-md:py-0.5";

/** On a phone a row is a card, and each cell says itself what it holds. */
function Cell({ head, children }: { head: string; children: React.ReactNode }) {
  return <td role="cell" className={cell}><span aria-hidden className="block text-xs text-muted-foreground md:hidden">{head}</span>{children}</td>;
}

interface RowProps {
  node: DiagramNode;
  state: DiagramState;
  words: DiagramWords;
  links: DiagramLinks;
  standing: boolean;
}

function Name({ node, state, links }: Omit<RowProps, "standing" | "words">) {
  const name = <Marked text={node.name} query={state.query} />;
  const opens = links.onOpen && (links.canOpen?.(node) ?? true);
  const spot = `row:${node.id}`;
  if (!opens) return <span tabIndex={-1} data-spot={spot} className="block rounded-md font-medium outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{name}</span>;
  return (
    <button type="button" role="link" data-spot={spot} className="cursor-pointer rounded-md text-left font-medium text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring max-md:-my-3 max-md:min-w-11 max-md:py-3" onClick={() => links.onOpen?.(node)}>
      {name}
    </button>
  );
}

function Row({ node, state, words, links, standing }: RowProps) {
  const Icon = node.icon;
  const go = (to: Neighbor) => (to.drawn ? state.toRow(to.node.id) : links.onElsewhere?.(to.node));
  const nothing = node.hidden ? "Nothing that you may open" : "Nothing";
  return (
    <tr role="row" className={cn("max-md:block max-md:border-t max-md:py-2", state.row === node.id && "bg-selected")}>
      <th role="rowheader" scope="row" className={cell}>
        <span className="flex items-start gap-2">
          <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-soft-foreground" />
          <span className="min-w-0">
            <Name node={node} state={state} links={links} />
            <span className="block text-xs text-muted-foreground">{aboutNode(node)}</span>
            {node.hidden ? <span className="block text-xs text-muted-foreground">Connected with {node.hidden === 1 ? "1 more item" : `${node.hidden} more items`} that you cannot open</span> : null}
          </span>
        </span>
      </th>
      <Cell head={words.from}><Names links={neighborsOf(node.id, "from", state, words, links)} nothing={nothing} onGo={go} /></Cell>
      <Cell head={words.to}><Names links={neighborsOf(node.id, "to", state, words, links)} nothing={nothing} onGo={go} /></Cell>
      {standing && <Cell head="Status">{node.status || node.change ? <Standing node={node} /> : <span className="text-xs text-muted-foreground">–</span>}</Cell>}
    </tr>
  );
}

/** The same facts as the drawing, one thing in a row. */
export function DiagramTable({ title, state, words, links }: { title: string; state: DiagramState; words: DiagramWords; links: DiagramLinks }) {
  const { facts, query, found, rows } = state;
  const shown = query.trim() ? found : facts.nodes;
  const standing = facts.nodes.some((n) => n.status || n.change);
  const left = shown.length - rows;
  if (shown.length === 0) {
    return (
      <div className="grid justify-items-start gap-2 p-3.5">
        <p className="wrap-anywhere">Nothing that is shown here matches “{query}”.</p>
        <Button variant="outline" onClick={() => { state.search(""); state.focusOn(facts.nodes.length > 6 ? "find" : "title"); }}>Clear the search</Button>
      </div>
    );
  }
  return (
    <div className="min-w-0">
      <table role="table" aria-label={`${title}, as a table`} className="w-full table-fixed max-md:block">
        <thead role="rowgroup" className="max-md:sr-only">
          <tr role="row">
            {["Name", words.from, words.to, ...(standing ? ["Status"] : [])].map((h) => <th key={h} role="columnheader" scope="col" className="px-2 py-1.75 text-left text-xs font-semibold text-soft-foreground">{h}</th>)}
          </tr>
        </thead>
        <tbody role="rowgroup" className="max-md:block">
          {shown.slice(0, rows).map((n) => <Row key={n.id} node={n} state={state} words={words} links={links} standing={standing} />)}
        </tbody>
      </table>
      {left > 0 && <Button variant="link" className="px-2" onClick={() => state.moreRows(shown)}>Show {Math.min(50, left)} more{left > 50 && `. ${left.toLocaleString("en-US")} are left`}</Button>}
    </div>
  );
}
