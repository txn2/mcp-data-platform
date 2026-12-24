import * as React from "react";
import { ChevronDown, ChevronRight, FoldVertical, Lock, UnfoldVertical } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { placesIn } from "@/lib/documentFind";
import { GROUP_PART, isBox, isGap, isHidden, isMore, rowsNear, searchTree, sizeOf, treeRows, wordsOf, type Box, type TreeMore, type TreePlace, type TreeRow, type TreeView } from "@/lib/documentTree";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { Button } from "./button";
import { CodeBlock } from "./code";
import { DocumentCard, FindBar, FindButton, Marked, ShowAs, useCopyText, useFind, useInView, type FindState } from "./document-parts";

/** A value longer than this is cut, and shown whole when asked. */
const LONG_VALUE = 320;
const CUT_AT = 240;

const VIEWS = [{ value: "list", label: "List" }, { value: "text", label: "Text" }] as const;
type View = (typeof VIEWS)[number]["value"];

export interface JsonBlockProps {
  title: string;
  /** What was sent or answered. Leave it out when there was nothing. */
  value?: unknown;
  /** The text as it came, when it cannot be read as JSON. */
  raw?: string;
  /** What to say when there is nothing. */
  none?: string;
}

/**
 * What a program sent or answered: names and values that open. The text is one
 * press away, for copying a part of it.
 */
export function JsonBlock({ title, value, raw, none = "It is empty." }: JsonBlockProps) {
  if (raw !== undefined) return <CodeBlock title={title} text={raw} language="This is not valid JSON, so it is shown as it came" />;
  if (value === undefined) return <DocumentCard title={title}><p className="text-muted-foreground">{none}</p></DocumentCard>;
  return isBox(value) ? <Values title={title} value={value} /> : <OneValue title={title} value={value} />;
}

function OneValue({ title, value }: { title: string; value: unknown }) {
  const text = JSON.stringify(value);
  const { button, refused } = useCopyText(text, title);
  return (
    <DocumentCard title={title} tools={button}>
      {refused}
      <code className="font-mono text-code wrap-anywhere">{text}</code>
    </DocumentCard>
  );
}

function Values({ title, value }: { title: string; value: Box }) {
  const [view, setView] = React.useState<View>("list");
  const [switched, setSwitched] = React.useState(false);
  const find = useFind();
  const text = React.useMemo(() => JSON.stringify(value, null, 2), [value]);
  const show = (next: View) => {
    setView(next);
    setSwitched(true);
    find.look(find.words);
  };
  const lead = <ShowAs key={view} label={`${title}, shown as`} value={view} onChange={show} options={[...VIEWS]} focus={switched} />;
  if (view === "text") return <CodeBlock title={title} text={text} language="JSON" lead={lead} find={find} />;
  return <Tree title={title} value={value} text={text} lead={lead} find={find} />;
}

const NOTHING_FOUND = { rows: [], places: [] };

/** The rows to draw: as the reader opened them, or what holds the words. */
function useRows(value: Box, find: FindState) {
  const [view, setView] = React.useState<TreeView>({ opened: {}, limits: {} });
  const [closed, setClosed] = React.useState<Record<string, boolean>>({});
  const words = find.open ? find.words : "";
  const found = React.useMemo(() => (words ? searchTree(value, words, closed) : NOTHING_FOUND), [value, words, closed]);
  // Moving to another place opens what the reader closed on the way there.
  const [moved, setMoved] = React.useState(find.moved);
  if (moved !== find.moved) {
    setMoved(find.moved);
    setClosed({});
  }
  const here: TreePlace | undefined = found.places[find.at];
  const rows = React.useMemo(() => (words ? rowsNear(found.rows, here?.path) : treeRows(value, view)), [words, found, here?.path, value, view]);
  const toggle = (row: TreeRow) => {
    if (words) setClosed((c) => ({ ...c, [row.path]: Boolean(row.open) }));
    else setView((v) => ({ ...v, opened: { ...v.opened, [row.path]: !row.open } }));
  };
  const showMore = (path: string) => setView((v) => ({ ...v, limits: { ...v.limits, [path]: (v.limits[path] ?? GROUP_PART) + GROUP_PART } }));
  const toggleAll = () => setView((v) => ({ ...v, opened: {}, all: !v.all }));
  return { words, rows, count: found.places.length, here, all: Boolean(view.all), toggle, toggleAll, showMore };
}

function Tree({ title, value, text, lead, find }: { title: string; value: Box; text: string; lead: React.ReactNode; find: FindState }) {
  const deepest = useIsMobile() ? 4 : 12;
  const { words, rows, count, here, all, toggle, toggleAll, showMore } = useRows(value, find);
  const copy = useCopyText(text, title);
  const hereRow = useInView(find.moved);
  const groups = Object.values(value).some((v) => isBox(v) && Object.keys(v).length > 0);
  return (
    <DocumentCard
      title={title}
      sub={sizeOf(value)}
      tools={<>
        {lead}
        <FindButton find={find} />
        {groups && !words && <Button type="button" variant="ghost" onClick={toggleAll}>{all ? <FoldVertical aria-hidden /> : <UnfoldVertical aria-hidden />}{all ? "Close all" : "Open all"}</Button>}
        {copy.button}
      </>}
    >
      <FindBar find={find} count={count} title={title} what="a name or a value" />
      {copy.refused}
      <div className="grid grid-cols-[minmax(0,1fr)]">
        {rows.length === 0 && <p className="text-muted-foreground">{words ? `Nothing here is called “${words}”, and no value has it.` : "No values"}</p>}
        {rows.map((row) => {
          const indent = Math.min(row.depth, deepest);
          if (isMore(row)) return <More key={`${row.path}/…`} row={row} indent={indent} onMore={() => showMore(row.path)} />;
          const at = here?.path === row.path ? here : undefined;
          return (
            <div key={row.path} ref={at && hereRow} className={cn("min-w-0 scroll-my-16 rounded-sm py-0.5 pr-1.5", at && "bg-selected")} style={indented(indent)}>
              {row.open === undefined ? <Value row={row} words={words} at={at} /> : <Group row={row} words={words} at={at} onToggle={() => toggle(row)} />}
            </div>
          );
        })}
      </div>
    </DocumentCard>
  );
}

const indented = (depth: number) => ({ paddingLeft: `calc(${depth} * 1.125rem + 0.375rem)` });

function More({ row, indent, onMore }: { row: TreeMore; indent: number; onMore: () => void }) {
  return (
    <div style={indented(indent)}>
      <Button type="button" variant="link" className="px-0" onClick={onMore}>
        Show {Math.min(GROUP_PART, row.more)} more{row.more > GROUP_PART && `. ${sayCount(row.more)} are left`}
      </Button>
    </div>
  );
}

interface RowProps {
  row: TreeRow;
  words: string;
  at?: TreePlace;
}

function Name({ row, words, at }: RowProps) {
  return (
    <span className={cn("min-w-0 wrap-anywhere", row.item ? "text-muted-foreground" : "font-medium")}>
      {row.item ? row.name : <Marked text={row.name} places={placesIn(row.name, words)} at={at?.part === "name" ? at.from : undefined} />}
    </span>
  );
}

function Group({ onToggle, ...props }: RowProps & { onToggle: () => void }) {
  const Arrow = props.row.open ? ChevronDown : ChevronRight;
  return (
    <button type="button" aria-expanded={props.row.open} onClick={onToggle} className="flex min-h-6.5 max-w-full cursor-pointer items-center gap-1.5 rounded-sm py-0.5 pr-1 text-left outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">
      <Arrow aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
      <Name {...props} />
      <span className="shrink-0 text-muted-foreground">{sizeOf(props.row.value as Box)}</span>
    </button>
  );
}

/** A value that is said in words of ours: nothing, empty or hidden. */
function Nothing({ hidden, children }: { hidden: boolean; children: React.ReactNode }) {
  return (
    <span className="inline-flex min-w-0 flex-[1_1_12.5rem] items-center gap-1 text-muted-foreground">
      {hidden && <Lock aria-hidden className="size-3.25 shrink-0" />}
      <span>{children}</span>
    </span>
  );
}

function Value({ row, words, at }: RowProps) {
  const [whole, setWhole] = React.useState(false);
  const said = wordsOf(row.value);
  const places = placesIn(said, words);
  const long = said.length > LONG_VALUE && !words;
  const shown = long && !whole ? `${said.slice(0, CUT_AT)}…` : said;
  const text = <Marked text={shown} places={places} at={at?.part === "value" ? at.from : undefined} />;
  return (
    <div className="flex flex-wrap gap-x-2.5 gap-y-0.5 py-1 pl-5">
      <span className={cn("max-w-full min-w-0 shrink-0", row.item ? "min-w-7" : "min-w-22.5 md:min-w-27.5")}><Name row={row} words={words} at={at} /></span>
      {isGap(row.value) ? <Nothing hidden={isHidden(row.value)}>{text}</Nothing> : <span className="min-w-0 flex-[1_1_12.5rem] font-mono text-code whitespace-pre-wrap wrap-anywhere">{text}</span>}
      {long && <Button type="button" variant="link" className="px-0" onClick={() => setWhole(!whole)}>{whole ? "Show less" : `Show all ${sayCount(said.length)} letters`}</Button>}
    </div>
  );
}
