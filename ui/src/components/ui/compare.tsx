import * as React from "react";
import { ChevronDown, ChevronUp, Download } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { changePlaces, compareLines, compareWords, countChanges, foldSame, shortenSame, sideBySide, type CompareLine, type Mark, type Piece, type Run } from "@/lib/compare";
import { plural, sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { CodeBox, Painted, useWrap, WrapButton } from "./code";
import { DocumentCard, ShowAs, TextBox, useInView } from "./document-parts";
import { Gap } from "./values";

const SIGN: Record<Mark, string> = { same: "", added: "+", removed: "−" };
const NAME: Record<Mark, string | undefined> = { same: undefined, added: "Added", removed: "Removed" };
const ROW: Record<Mark, string | undefined> = { same: undefined, added: "bg-ok/10", removed: "bg-destructive/10" };

/** The changes of one comparison, and the one the reader is at. */
export function usePlace(lines: CompareLine[]) {
  const places = React.useMemo(() => changePlaces(lines), [lines]);
  const [state, set] = React.useState<{ of: CompareLine[]; at: number | null; moved: number }>({ of: lines, at: null, moved: 0 });
  // Another comparison starts before its first change.
  const at = state.of === lines ? state.at : null;
  const step = (by: 1 | -1) => {
    const from = at ?? (by === 1 ? -1 : 0);
    set({ of: lines, at: (from + by + places.length) % places.length, moved: state.moved + 1 });
  };
  return { count: places.length, at, line: at === null ? undefined : places[at], moved: state.moved, step };
}

export type Place = ReturnType<typeof usePlace>;

/** "1 of 3 places", with the way to the one before and the next one. */
export function PlaceSteps({ place }: { place: Place }) {
  if (place.count < 2) return null;
  const count = plural(place.count, "place");
  return (
    <span className="flex items-center gap-1">
      <span role="status" className="text-muted-foreground">{place.at === null ? count : `${sayCount(place.at + 1)} of ${count}`}</span>
      <IconButton label="The change before" onClick={() => place.step(-1)}><ChevronUp aria-hidden /></IconButton>
      <IconButton label="The next change" onClick={() => place.step(1)}><ChevronDown aria-hidden /></IconButton>
    </span>
  );
}

/** Words of one text: what was added and what was removed. */
export function ChangedWords({ words, plain }: { words: Piece[]; plain?: boolean }) {
  return (
    <>
      {words.map((w, i) => {
        if (w.mark === "same") return w.text;
        const Tag = w.mark === "added" ? "ins" : "del";
        const look = w.mark === "added" ? "bg-ok/20 decoration-ok" : "bg-destructive/20 decoration-destructive";
        return <Tag key={i} className={cn("rounded-xs wrap-anywhere [del+&]:ml-1", look, plain && "no-underline")}>{!plain && <span className="sr-only">{NAME[w.mark]}: </span>}{w.text}</Tag>;
      })}
    </>
  );
}

/** What changed in one written text, word by word, whole. */
export function CompareText({ label, before, after }: { /** "What changed in the text" */ label: string; before: string; after: string }) {
  const words = React.useMemo(() => compareWords(before, after), [before, after]);
  if (before === after) return <><p>The text is the same.</p><TextBox label={label}>{after}</TextBox></>;
  return (
    <>
      <p className="text-xs text-muted-foreground"><ins>Underlined</ins> was added, <del>struck out</del> was removed.</p>
      <TextBox label={label}><ChangedWords words={words} /></TextBox>
    </>
  );
}

const NUMBER = "w-[calc(var(--digits)+0.5rem)] shrink-0 pr-2 text-right text-muted-foreground select-none md:w-[calc(var(--digits)+1rem)] md:pr-3";

function Line({ line, numbers, here, code, rowRef }: { line: CompareLine; numbers: (number | undefined)[]; here: boolean; code: boolean; rowRef?: React.Ref<HTMLDivElement> }) {
  const name = NAME[line.mark];
  return (
    <div ref={rowRef} data-mark={line.mark} className={cn("flex min-w-0 scroll-my-16", ROW[line.mark], here && "shadow-[inset_3px_0_0_var(--color-ring)]")}>
      {numbers.map((n, i) => <span key={i} aria-hidden className={NUMBER}>{n}</span>)}
      <span {...(name ? { role: "img", "aria-label": name } : { "aria-hidden": true })} className={cn("w-4 shrink-0 font-semibold select-none", line.mark === "added" ? "text-ok" : "text-destructive")}>{SIGN[line.mark]}</span>
      <span className="min-w-0 flex-1 pr-3 whitespace-pre group-data-wrap:wrap-anywhere group-data-wrap:whitespace-pre-wrap">
        {line.words ? <ChangedWords words={line.words} plain /> : code && line.mark === "same" ? <Painted text={line.text} /> : line.text}
        {line.text === "" && " "}
      </span>
    </div>
  );
}

/** The most lines drawn before the reader asks for the rest. */
const DRAWN = 400;

export interface ComparedLinesProps {
  label: string;
  lines: CompareLine[];
  place: Place;
  wrap: boolean;
  /** Before and after beside each other. */
  side?: boolean;
  /** Code, in letters of one width. Leave it out for sentences. */
  code?: boolean;
}

/** Two texts as one, line by line: what changed with a little around it, the rest folded. */
export function ComparedLines({ label, lines, place, wrap, side = false, code = false }: ComparedLinesProps) {
  const [opened, setOpened] = React.useState<ReadonlySet<number>>(new Set());
  const [whole, setWhole] = React.useState(false);
  const box = React.useRef<HTMLDivElement>(null);
  const hereRow = useInView(place.moved);
  const runs = React.useMemo(() => foldSame(lines), [lines]);
  // The change the reader went to is drawn, however far down it is.
  const parts = drawnRuns(runs, opened, whole ? Infinity : DRAWN + (place.line ?? 0));
  const Rows = side ? BesideRows : OneRows;
  const open = (run: Run) => {
    setOpened(new Set(opened).add(run.from));
    box.current?.focus();
  };
  return (
    <>
      <CodeBox label={label} wrap={wrap || side} boxRef={box} prose={!code} count={lines.length}>
        {parts.runs.map((run) => run.folded
          ? <Fold key={run.from} count={run.to - run.from} onOpen={() => open(run)} />
          : <Rows key={run.from} lines={lines} from={run.from} to={run.to} here={place.line} hereRow={hereRow} code={code} />)}
      </CodeBox>
      {parts.cut && (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" onClick={() => { setWhole(true); box.current?.focus(); }}>Show the rest</Button>
          <span className="text-muted-foreground">Not all lines are shown yet, to keep this quick.</span>
        </div>
      )}
    </>
  );
}

/** The runs to draw, up to a number of lines, with those the reader opened. */
function drawnRuns(runs: Run[], opened: ReadonlySet<number>, most: number): { runs: Run[]; cut: boolean } {
  const out: Run[] = [];
  let left = most;
  for (const run of runs) {
    if (left <= 0) return { runs: out, cut: true };
    const folded = run.folded && !opened.has(run.from);
    const to = folded ? run.to : Math.min(run.to, run.from + left);
    if (!folded) left -= to - run.from;
    out.push({ folded, from: run.from, to });
    if (to < run.to) return { runs: out, cut: true };
  }
  return { runs: out, cut: false };
}

interface RowsProps {
  lines: CompareLine[];
  from: number;
  to: number;
  /** The line the reader is at. */
  here?: number;
  hereRow: React.Ref<HTMLDivElement>;
  code: boolean;
}

function OneRows({ lines, from, to, here, hereRow, code }: RowsProps) {
  return lines.slice(from, to).map((line, k) => {
    const isHere = from + k === here;
    return <Line key={k} line={line} numbers={[line.before, line.after]} here={isHere} code={code} rowRef={isHere ? hereRow : undefined} />;
  });
}

function BesideRows({ lines, from, to, here, hereRow, code }: RowsProps) {
  const half = (i: number | null, side: "before" | "after") => {
    if (i === null) return <div className="bg-muted" />;
    const line = lines[i]!;
    // A line that stays the same is on both sides, and never the place.
    const isHere = i === here;
    return <Line line={line} numbers={[line[side]]} here={isHere} code={code} rowRef={isHere ? hereRow : undefined} />;
  };
  return sideBySide(lines, from, to).map(([before, after], k) => (
    <div key={k} className="grid grid-cols-2 divide-x">{half(before, "before")}{half(after, "after")}</div>
  ));
}

function Fold({ count, onOpen }: { count: number; onOpen: () => void }) {
  return (
    <div className="border-y py-0.5 pl-3 font-sans">
      <Button type="button" variant="link" onClick={onOpen}>Show {plural(count, "line")} that {count === 1 ? "stays" : "stay"} the same</Button>
    </div>
  );
}

const SAME = "Both are the same. Nothing would change.";

/** What changed in code: a query, a script or a file in a request. */
export function CompareCode({ title, before, after, none = SAME }: { title: string; before: string; after: string; none?: string }) {
  const lines = React.useMemo(() => compareLines(before, after), [before, after]);
  const place = usePlace(lines);
  const wrapping = useWrap();
  if (place.count === 0) return <DocumentCard title={title}><p>{none}</p></DocumentCard>;
  const { added, removed } = countChanges(lines);
  return (
    <DocumentCard title={title} sub={`${plural(added, "line")} added, ${sayCount(removed)} removed`} tools={<><PlaceSteps place={place} /><WrapButton {...wrapping} /></>}>
      <ComparedLines label={`${title}, what changed`} lines={lines} place={place} wrap={wrapping.wrap} code />
    </DocumentCard>
  );
}

export interface ValueChange {
  name: string;
  before?: string | null;
  after?: string | null;
}

/** Together, texts longer than this are compared word by word. */
const LONG_TEXT = 90;
const FIRST_CHANGES = 12;

const isLong = (c: ValueChange) => (c.before?.length ?? 0) + (c.after?.length ?? 0) > LONG_TEXT;

export interface CompareValuesProps {
  title: string;
  /** Every value there is, also those that stay the same: they are counted. */
  values: ValueChange[];
  none?: string;
  /** Set when it is too much to compare here: why, and a way to get both. */
  tooLarge?: { text: string; onDownload: () => void };
}

/** What changes in the values of a thing: before and after, or word by word in a long text. */
export function CompareValues({ tooLarge, ...props }: CompareValuesProps) {
  if (!tooLarge) return <Changes {...props} />;
  return (
    <DocumentCard title={props.title}>
      <p className="font-semibold">{tooLarge.text}</p>
      <div><Button type="button" variant="outline" onClick={tooLarge.onDownload}><Download aria-hidden />Download both</Button></div>
    </DocumentCard>
  );
}

function sayChanges(changed: number, same: number) {
  if (same === 0) return plural(changed, "change");
  return `${plural(changed, "change")}, ${same} ${same === 1 ? "stays" : "stay"} the same`;
}

function Changes({ title, values, none = SAME }: Omit<CompareValuesProps, "tooLarge">) {
  const phone = useIsMobile();
  const [view, setView] = React.useState<"one" | "two">("one");
  const [all, setAll] = React.useState(false);
  const heading = React.useRef<HTMLHeadingElement>(null);
  const changed = values.filter((v) => (v.before ?? "") !== (v.after ?? ""));
  if (changed.length === 0) return <DocumentCard title={title}><p>{none}</p></DocumentCard>;
  return (
    <DocumentCard
      title={title}
      titleRef={heading}
      sub={sayChanges(changed.length, values.length - changed.length)}
      tools={!phone && changed.some(isLong) && <ShowAs label="Long texts" value={view} onChange={setView} options={[{ value: "one", label: "Together" }, { value: "two", label: "Side by side" }]} />}
    >
      {(all ? changed : changed.slice(0, FIRST_CHANGES)).map((c) => <ChangedValue key={c.name} change={c} side={view === "two" && !phone} />)}
      {!all && changed.length > FIRST_CHANGES && (
        <div><Button type="button" variant="link" className="px-0" onClick={() => { setAll(true); heading.current?.focus(); }}>Show all {changed.length} changes</Button></div>
      )}
    </DocumentCard>
  );
}

const TEXT = "leading-relaxed whitespace-pre-wrap wrap-anywhere";

function ChangedValue({ change, side }: { change: ValueChange; side: boolean }) {
  const { name, before, after } = change;
  const words = before && after && isLong(change) ? compareWords(before, after) : null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1 border-t pt-2.5">
      <h4 className="font-semibold wrap-anywhere">{name}</h4>
      {words && !side ? <Together words={words} /> : (
        <div className={cn("grid gap-x-5 gap-y-1", isLong(change) ? "md:grid-cols-2" : "grid-cols-2")}>
          <Side label="Before" text={before} words={words?.filter((w) => w.mark !== "added")} />
          <Side label="After" text={after} words={words?.filter((w) => w.mark !== "removed")} />
        </div>
      )}
    </div>
  );
}

function Side({ label, text, words }: { label: string; text?: string | null; words?: Piece[] }) {
  return (
    <div className="min-w-0">
      <span className="text-muted-foreground">{label}</span>
      <p className={TEXT}>{words ? <ChangedWords words={words} /> : text || <Gap kind="none">Not set</Gap>}</p>
    </div>
  );
}

function Together({ words }: { words: Piece[] }) {
  const [whole, setWhole] = React.useState(false);
  const short = shortenSame(words);
  return (
    <>
      <p className={TEXT}><ChangedWords words={whole ? words : short.words} /></p>
      {short.shortened && <div><Button type="button" variant="link" className="px-0" onClick={() => setWhole(!whole)}>{whole ? "Show only what changed" : "Show the whole text"}</Button></div>}
    </>
  );
}
