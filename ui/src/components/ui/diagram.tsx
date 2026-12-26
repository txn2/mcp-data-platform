import * as React from "react";
import { ChevronDown, ChevronUp, Search, TriangleAlert } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { failed, type DiagramFacts } from "@/lib/diagram";
import { useDiagram, type DiagramState } from "@/lib/diagramState";
import { useLatest } from "@/lib/useLatest";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { DiagramDrawing, tooManyLines, type DiagramWords } from "./diagram-drawing";
import { DiagramPanel, type DiagramLinks } from "./diagram-panel";
import { DiagramTable } from "./diagram-table";
import { boxClass } from "./field";
import { Loading, Note, Say } from "./say";

export interface DiagramProps extends DiagramLinks {
  title: string;
  /** What is linked with what. Keep the same object between renders: the drawing is
   * laid out again whenever it changes. */
  data: DiagramFacts;
  /** The name of each column, by its number, from left to right. */
  heads: Readonly<Record<number, string>>;
  /** What one of them is called, and several: "part", "parts". */
  noun?: [one: string, several: string];
  words?: Partial<DiagramWords>;
  /** What is said when there is nothing to draw. */
  none: string;
  /** What a solid and a dashed line mean, when it is not data that moves. */
  lines?: string;
  /** Says which two versions are beside each other. The changes are then counted. */
  compared?: string;
  loading?: boolean;
  failed?: boolean;
  onRetry?: () => void;
  /** The one that is chosen when it opens. */
  start?: string;
  /** Told whenever another one is chosen, and with null when none is any more. */
  onChoose?: (id: string | null) => void;
}

const WORDS: DiagramWords = { from: "Comes from", to: "Goes to", start: "Nothing comes before it.", end: "Nothing comes after it.", unit: "calls" };
const count = (n: number, [one, several]: [string, string]) => `${n.toLocaleString("en-US")} ${n === 1 ? one : several}`;
/** With fewer than this everything is in view, so there is nothing to look for. */
const SEARCHED = 6;

function Switch({ table, onChange }: { table: boolean; onChange: (table: boolean) => void }) {
  return (
    <div role="group" aria-label="Shown as" className="flex shrink-0 overflow-hidden rounded-md border border-input">
      {[false, true].map((t) => (
        <button key={String(t)} type="button" aria-pressed={table === t} className="h-control min-w-11 cursor-pointer border-l border-l-border bg-card px-2.5 outline-none first:border-l-0 hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring aria-pressed:bg-selected aria-pressed:font-medium aria-pressed:text-link" onClick={() => onChange(t)}>
          {t ? "Table" : "Drawing"}
        </button>
      ))}
    </div>
  );
}

function Find({ title, state, table }: { title: string; state: DiagramState; table: boolean }) {
  const { query, found, match } = state;
  const said = () => {
    if (found.length === 0) return "Nothing matches";
    return table ? count(found.length, ["match", "matches"]) : `${match + 1} of ${found.length}`;
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") state.toMatch(e.shiftKey ? -1 : 1);
    else if (e.key === "Escape" && query) state.search("");
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  return (
    <div className="flex min-w-0 flex-[1_1_16rem] items-center gap-1.5 max-md:basis-full">
      <div className="relative min-w-0 flex-[0_1_17.5rem] max-md:flex-1">
        <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <input type="search" data-spot="find" aria-label={`Find in ${title}`} placeholder="Find a name or a kind" className={cn(boxClass, "pl-8.5")} value={query} onChange={(e) => state.search(e.target.value)} onKeyDown={onKeyDown} />
      </div>
      {query.trim() && <span role="status" className="shrink-0 text-xs text-muted-foreground">{said()}</span>}
      {query.trim() && !table && (
        <>
          <IconButton label="The one before" disabled={found.length < 2} onClick={() => state.toMatch(-1)}><ChevronUp aria-hidden /></IconButton>
          <IconButton label="The next one" disabled={found.length < 2} onClick={() => state.toMatch(1)}><ChevronDown aria-hidden /></IconButton>
        </>
      )}
    </div>
  );
}

/** What a diagram of one thing says, since there is no line to follow. */
function alone(state: DiagramState, known: DiagramFacts) {
  const n = state.facts.nodes[0]!;
  if (known.edges.some((e) => e.from === n.id || e.to === n.id)) return "What it is linked to is not drawn here. Press it to see that.";
  return n.hidden ? "It is linked only to items that you cannot open." : "Nothing is linked to it.";
}

const DATA_LINES = "A solid line shows data moving. A dashed line means one item starts another.";

/** What the lines, borders and marks of this drawing mean: only those that are in it. */
function sayLines({ edges }: DiagramFacts, lines: string | undefined, unit: string) {
  if (edges.some((e) => e.weight)) return `Wider lines mean more ${unit}.`;
  return lines ?? (edges.some((e) => e.starts) && DATA_LINES);
}

function sayLegend(state: DiagramState, { lines, known }: Pick<DiagramProps, "lines" | "known">, unit: string, phone: boolean) {
  const { nodes } = state.facts;
  const says = [
    tooManyLines(state) && !state.chosen && "There are many links, so they show when you choose something.",
    sayLines(state.facts, lines, unit),
    nodes.some(failed) && "A red border means it failed.",
    !state.allOpen && "A double border marks a group. Open it to see its items.",
    nodes.some((n) => n.change?.mark === "gone") && "Struck through: it was removed.",
    nodes.length < 2 ? alone(state, known ?? state.facts) : "Select an item to see its links.",
    nodes.length > 1 && !phone && "Drag to move the diagram, or use the arrow keys.",
  ];
  return says.filter(Boolean).join(" ");
}

function Compared({ text, data }: { text: string; data: DiagramFacts }) {
  const of = (mark: string) => data.nodes.filter((n) => n.change?.mark === mark).length;
  return <Note><b>{text}</b> {of("new")} new, {of("changed")} changed, {of("gone")} removed.</Note>;
}

function Tools({ title, state, table }: { title: string; state: DiagramState; table: boolean }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3.5 gap-y-2">
      <Find title={title} state={state} table={table} />
      {!table && state.folds.length > 0 && <Button variant="ghost" onClick={() => state.foldAll(!state.allOpen)}>{state.allOpen ? "Close all groups" : "Open all groups"}</Button>}
    </div>
  );
}

function Title({ children }: { children: React.ReactNode }) {
  return <h3 tabIndex={-1} data-spot="title" className="min-w-0 text-base font-semibold break-words outline-none">{children}</h3>;
}

const frame = "@container grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5 rounded-lg border bg-card p-3.5";

/** Tells the page which one is chosen, after it changed. */
function useTold(state: DiagramState, onChoose: DiagramProps["onChoose"]) {
  const chosen = state.chosen?.id ?? null;
  const told = React.useRef(chosen);
  const latest = useLatest(onChoose);
  React.useEffect(() => {
    if (told.current === chosen) return;
    told.current = chosen;
    latest.current?.(chosen);
  }, [chosen, latest]);
}

function Shown(props: DiagramProps & { state: DiagramState }) {
  const { state, title, data, heads, noun = ["item", "items"], compared, start: _start, onChoose, ...links } = props;
  useTold(state, onChoose);
  const words = { ...WORDS, ...props.words };
  const phone = useIsMobile();
  // A drawing needs room, so a phone begins with the table.
  const [asked, setAsked] = React.useState<boolean | null>(null);
  const table = asked ?? phone;
  const { nodes, edges } = data;
  const change = (t: boolean) => {
    setAsked(t);
    if (!t) state.toDrawing();
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key !== "Escape" || !state.chosen || table) return;
    e.stopPropagation();
    state.letGo();
  };
  return (
    <section ref={state.root} data-slot="diagram" aria-label={title} className={frame} onKeyDown={onKeyDown}>
      <div className="flex flex-wrap items-center justify-between gap-x-3.5 gap-y-2">
        <Title>{title} <span className="text-xs font-normal text-muted-foreground">{count(nodes.length, noun)}, {count(edges.length, ["link", "links"])}</span></Title>
        {nodes.length > 1 && <Switch table={table} onChange={change} />}
      </div>
      {compared && <Compared text={compared} data={data} />}
      {nodes.length > SEARCHED && <Tools title={title} state={state} table={table} />}
      {table ? (
        <DiagramTable title={title} state={state} words={words} links={links} />
      ) : (
        <div className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] items-start gap-3", state.chosen && "@5xl:grid-cols-[minmax(0,1fr)_17rem]")}>
          <DiagramDrawing title={title} heads={heads} state={state} words={words} legend={sayLegend(state, props, words.unit, phone)} />
          {state.chosen && <DiagramPanel node={state.chosen} state={state} words={words} links={links} />}
        </div>
      )}
    </section>
  );
}

/**
 * What is connected with what, read from left to right, as a drawing and as a table
 * with the same facts. Choosing one shows everything before and after it. For one
 * step only, two lists say it better.
 */
export function Diagram(props: DiagramProps) {
  const { title, data, loading, failed: broken, onRetry, start } = props;
  const state = useDiagram(data, start);
  const waited = React.useRef(false);
  // The button that asked again is gone, and so is what stood in its place.
  React.useEffect(() => {
    if (!waited.current) return;
    if (!loading) waited.current = false;
    if (document.activeElement === document.body) state.root.current?.querySelector<HTMLElement>('[data-spot="title"]')?.focus();
  });
  if (!loading && !broken && data.nodes.length > 0) return <Shown {...props} state={state} />;
  const retry = onRetry && (() => {
    waited.current = true;
    onRetry();
  });
  return (
    <section ref={state.root} data-slot="diagram" aria-label={title} className={frame}>
      <Title>{title}</Title>
      <Instead {...props} onRetry={retry} />
    </section>
  );
}

/** What stands in the place of the drawing while there is none. */
function Instead({ title, none, loading, failed: broken, onRetry }: DiagramProps) {
  if (loading) return <Loading label={`Loading ${title}`} />;
  if (!broken) return <p className="text-xs text-muted-foreground">{none}</p>;
  return <Say error small icon={TriangleAlert} title="The diagram could not be loaded" actions={onRetry && <Button onClick={onRetry}>Try again</Button>}>The rest of the page is right.</Say>;
}
