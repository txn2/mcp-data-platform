import * as React from "react";
import { ArrowLeft, Maximize2, TriangleAlert, WrapText } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { findInLines, paint, type Found } from "@/lib/documentFind";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { DocumentCard, FindBar, FindButton, Marked, useCopyText, useFind, useInView, type FindState } from "./document-parts";
import { Sheet } from "./sheet";

/** How many lines a long text starts with. */
const FIRST = 14;
/** Leaving fewer than this behind a button is not worth the press. */
const FEW = 4;
/** The most lines added at once: 10,000 together make the page slow. */
const MORE = 400;
/** A line longer than this can be wrapped. */
const LONG = 90;
/** From here on the size in bytes says more than the number of lines. */
const LARGE = 2_000;

const NO_PLACES: Found[] = [];

const KINDS = { plain: undefined, remark: "text-muted-foreground italic", string: "text-ok" };

/** One line of code: remarks and texts have a color, the rest reads without one. */
export function Painted({ text }: { text: string }) {
  return <>{paint(text).map((p, i) => (p.kind === "plain" ? p.text : <span key={i} className={KINDS[p.kind]}>{p.text}</span>))}</>;
}

/** The mistake a text has, on its line. */
export interface CodeMistake {
  line: number;
  text: React.ReactNode;
}

/** What a page can ask of a block of code. */
export interface CodeHandle {
  /** Shows a line, counted from 1, and moves the cursor to the text. */
  goToLine: (line: number) => void;
}

interface CodeBlockProps {
  title: string;
  text: string;
  /** "Python", or what else is true of it. */
  language?: string;
  /** What to say when there is no text. */
  none?: string;
  mistake?: CodeMistake;
  /** Another way to see the same thing, before the other buttons. */
  lead?: React.ReactNode;
  /** The search, when it is shared with that other way. */
  find?: FindState;
  ref?: React.Ref<CodeHandle>;
}

type Range = [from: number, to: number];

/** Which lines are drawn. */
function useRange(count: number, whole: boolean) {
  const start: Range = [0, whole ? Math.min(count, MORE) : count <= FIRST + FEW ? count : FIRST];
  const [chosen, setRange] = React.useState<Range | null>(null);
  const range = chosen ?? start;
  /** Draws a line, with what is around it. */
  const reach = (line: number) => {
    if (line >= range[0] && line < range[1]) return;
    setRange(count <= MORE ? [0, count] : [Math.max(0, line - 100), Math.min(count, line + 100)]);
  };
  return { range, changed: chosen !== null, setRange, reach };
}

function CodeLine({ line, text, bad, places, at, rowRef }: {
  line: number;
  text: string;
  bad: boolean;
  places: Found[];
  /** Where in the line the reader is, if they are on it. */
  at?: number;
  rowRef?: React.Ref<HTMLDivElement>;
}) {
  return (
    <div ref={rowRef} className={cn("flex scroll-my-16", bad && "bg-error-surface shadow-[inset_3px_0_0_var(--color-destructive)]", at !== undefined && "bg-selected")}>
      <span aria-hidden className={cn("sticky left-0 w-[calc(var(--digits)+0.75rem)] shrink-0 bg-background pr-2 text-right text-muted-foreground select-none md:w-[calc(var(--digits)+1.5rem)] md:pr-3", bad && "bg-error-surface font-semibold text-destructive shadow-[inset_3px_0_0_var(--color-destructive)]", at !== undefined && "bg-selected")}>{line + 1}</span>
      <span className="min-w-0 flex-1 pr-3 whitespace-pre group-data-wrap:wrap-anywhere group-data-wrap:whitespace-pre-wrap">
        {places.length ? <Marked text={text} places={places} at={at} /> : <Painted text={text} />}
        {text === "" && " "}
        {bad && <span className="sr-only">This line has the mistake</span>}
      </span>
    </div>
  );
}

/** The box the lines stand in. Wide lines scroll inside it, unless they wrap. */
export function CodeBox({ label, wrap, prose = false, count, boxRef, children }: { label: string; wrap: boolean; /** Sentences, not code. */ prose?: boolean; /** How many lines there are, for the width of their numbers. */ count: number; boxRef?: React.Ref<HTMLDivElement>; children: React.ReactNode }) {
  return (
    <div ref={boxRef} role="group" aria-label={label} tabIndex={0} data-wrap={wrap || undefined} style={{ "--digits": `${Math.max(3, String(count).length)}ch` } as React.CSSProperties} className="group max-h-140 overflow-auto rounded-md border bg-background outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring">
      <div className={cn("min-w-max py-1.5 group-data-wrap:min-w-0", !prose && "font-mono text-code")}>{children}</div>
    </div>
  );
}

/** Long lines go to the side, except on a phone, until the reader says otherwise. */
export function useWrap() {
  const phone = useIsMobile();
  const [chosen, set] = React.useState<boolean | null>(null);
  const wrap = chosen ?? phone;
  return { wrap, toggle: () => set(!wrap) };
}

export function WrapButton({ wrap, toggle }: ReturnType<typeof useWrap>) {
  return (
    <Button type="button" variant="ghost" aria-pressed={wrap} className="aria-pressed:bg-selected aria-pressed:text-link" onClick={toggle}>
      <WrapText aria-hidden />Wrap lines
    </Button>
  );
}

function moreLabel([from, to]: Range, count: number) {
  const left = count - to;
  if (left > MORE) return `Show ${sayCount(MORE)} more. ${sayCount(left)} are left`;
  return from > 0 ? `Show the last ${plural(left, "line")}` : `Show all ${sayCount(count)} lines`;
}

function About({ language, lines, text }: { language?: string; lines: number; text: string }) {
  return <>{[language, plural(lines, "line"), lines > LARGE && formatBytes(new Blob([text]).size)].filter(Boolean).join(", ")}</>;
}

/** The whole text over the page, with the way back. */
function OpenInFull(block: Pick<CodeBlockProps, "title" | "text" | "language" | "mistake">) {
  const [open, setOpen] = React.useState(false);
  const close = () => setOpen(false);
  return (
    <>
      <Button type="button" variant="ghost" onClick={() => setOpen(true)}><Maximize2 aria-hidden />Open in full</Button>
      <Sheet open={open} wide dirty={false} startAt="title" title={block.title} onClose={close} footer={<Button type="button" variant="outline" onClick={close}><ArrowLeft aria-hidden />Back to the page</Button>}>
        <Block {...block} whole />
      </Sheet>
    </>
  );
}

function MistakeNote({ mistake, onGo }: { mistake: CodeMistake; onGo: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <TriangleAlert aria-hidden className="size-4 shrink-0 text-destructive" />
      <span className="min-w-0 flex-[1_1_13rem] wrap-anywhere"><b>Line {sayCount(mistake.line)}:</b> {mistake.text}</span>
      <Button type="button" variant="link" className="px-0" onClick={onGo}>Go to the line</Button>
    </div>
  );
}

function LinkRow({ onClick, children }: { onClick: () => void; children: React.ReactNode }) {
  return <div><Button type="button" variant="link" className="px-0" onClick={onClick}>{children}</Button></div>;
}

/** Which places the reader is looking for, by line, and the one they are at. */
function usePlaces(lines: string[], find: FindState, reach: (line: number) => void) {
  const words = find.open ? find.words : "";
  const found = React.useMemo(() => findInLines(lines, words), [lines, words]);
  const byLine = React.useMemo(() => {
    const map = new Map<number, Found[]>();
    for (const f of found) map.set(f.line, [...(map.get(f.line) ?? []), f]);
    return map;
  }, [found]);
  const here: Found | undefined = found[find.at];
  // The line the reader is at may be one that is not drawn yet.
  const [seen, setSeen] = React.useState(0);
  if (here && seen !== find.moved) {
    setSeen(find.moved);
    reach(here.line);
  }
  return { found, byLine, here };
}

function Block(props: CodeBlockProps & { whole?: boolean }) {
  if (props.text) return <FilledBlock {...props} />;
  return <DocumentCard title={props.title} tools={props.lead}><p className="text-muted-foreground">{props.none ?? "It is empty."}</p></DocumentCard>;
}

type LinesProps = {
  lines: string[];
  range: Range;
  label: string;
  wrap: boolean;
  mistake?: CodeMistake;
  places: ReturnType<typeof usePlaces>;
  /** The line the reader was sent to. */
  sent: number;
  hereRow: React.Ref<HTMLDivElement>;
  sentRow: React.Ref<HTMLDivElement>;
  boxRef: React.Ref<HTMLDivElement>;
};

function Lines({ lines, range: [from, to], label, wrap, mistake, places: { byLine, here }, sent, hereRow, sentRow, boxRef }: LinesProps) {
  return (
    <CodeBox label={label} wrap={wrap} boxRef={boxRef} count={lines.length}>
      {lines.slice(from, to).map((text, j) => {
        const i = from + j;
        const isHere = here?.line === i;
        const rowRef = isHere ? hereRow : i === sent ? sentRow : undefined;
        return <CodeLine key={i} line={i} text={text} bad={mistake?.line === i + 1} places={byLine.get(i) ?? NO_PLACES} at={isHere ? here.from : undefined} rowRef={rowRef} />;
      })}
    </CodeBox>
  );
}

/** Goes to a line, and brings it into view. */
function useLineJump(reach: (line: number) => void, box: React.RefObject<HTMLDivElement | null>) {
  const [sent, setSent] = React.useState({ line: -1, times: 0 });
  const row = useInView(sent.times, true);
  const goToLine = (line: number) => {
    reach(line - 1);
    setSent((s) => ({ line: line - 1, times: s.times + 1 }));
    box.current?.focus({ preventScroll: true });
  };
  return { sent: sent.line, row, goToLine };
}

function FilledBlock({ title, text, language, mistake, lead, find: shared, ref, whole = false }: CodeBlockProps & { whole?: boolean }) {
  const find = useFind(shared);
  const lines = React.useMemo(() => text.split("\n"), [text]);
  const count = lines.length;
  const big = count > FIRST + FEW;
  const wide = React.useMemo(() => lines.some((l) => l.length > LONG), [lines]);
  const { range, changed, setRange, reach } = useRange(count, whole);
  const wrapping = useWrap();
  const copy = useCopyText(text, title);
  const box = React.useRef<HTMLDivElement>(null);
  const places = usePlaces(lines, find, reach);
  const hereRow = useInView(find.moved);
  const { sent, row: sentRow, goToLine } = useLineJump(reach, box);
  React.useImperativeHandle(ref, () => ({ goToLine }));
  return (
    <DocumentCard bare={whole} title={title} sub={<About language={language} lines={count} text={text} />} tools={<>
      {lead}
      {(big || shared) && <FindButton find={find} />}
      {wide && <WrapButton {...wrapping} />}
      {copy.button}
      {big && !whole && <OpenInFull title={title} text={text} language={language} mistake={mistake} />}
    </>}>
      <FindBar find={find} count={places.found.length} title={title} what="a word" />
      {copy.refused}
      {mistake && <MistakeNote mistake={mistake} onGo={() => goToLine(mistake.line)} />}
      <Earlier range={range} setRange={setRange} box={box} />
      <Lines lines={lines} range={range} label={`${title}, text`} wrap={wrapping.wrap} mistake={mistake} places={places} sent={sent} hereRow={hereRow} sentRow={sentRow} boxRef={box} />
      <Rest range={range} count={count} foldable={big && changed && !whole} setRange={setRange} />
    </DocumentCard>
  );
}

function Earlier({ range: [from, to], setRange, box }: { range: Range; setRange: (range: Range) => void; box: React.RefObject<HTMLDivElement | null> }) {
  if (from === 0) return null;
  const show = () => {
    // The button goes when the first line is reached: the text gets the cursor.
    if (from <= MORE) box.current?.focus();
    setRange([Math.max(0, from - MORE), to]);
  };
  return <LinkRow onClick={show}>Show the {sayCount(Math.min(from, MORE))} lines before</LinkRow>;
}

/** The way to the lines that are not shown yet, or back to the first ones. */
function Rest({ range: [from, to], count, foldable, setRange }: { range: Range; count: number; foldable: boolean; setRange: (range: Range | null) => void }) {
  if (to >= count && !foldable) return null;
  const more = to < count;
  return <LinkRow onClick={() => setRange(more ? [from, Math.min(count, to + MORE)] : null)}>{more ? moreLabel([from, to], count) : "Show fewer"}</LinkRow>;
}

/**
 * Code or printed text, to read inside a page. A long one starts with its first
 * lines; the rest is a press away, and Find looks through all of it.
 */
export function CodeBlock(props: CodeBlockProps) {
  return <Block {...props} />;
}

/** An address, a command or a few lines that go somewhere else. */
export function CopyLine({ title, help, text }: { title: string; help?: React.ReactNode; text: string }) {
  const { button, refused } = useCopyText(text, title);
  const wide = text.length > 70 || text.includes("\n");
  return (
    <div className="grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-1.5">
      <div className="font-semibold">{title}</div>
      {help && <p className="text-xs text-muted-foreground">{help}</p>}
      <div className={cn("flex gap-2 rounded-md border bg-background p-1 pl-2.5", wide ? "items-start max-md:flex-col max-md:items-stretch" : "items-center")}>
        <code
          {...(wide ? { tabIndex: 0, role: "group", "aria-label": `${title}, text` } : {})}
          className={cn("min-w-0 flex-1 font-mono text-code", wide ? "overflow-auto py-1.5 whitespace-pre outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring" : "wrap-anywhere")}
        >
          <PaintedLines text={text} />
        </code>
        <span className="shrink-0 max-md:self-end">{button}</span>
      </div>
      {refused}
    </div>
  );
}

function PaintedLines({ text }: { text: string }) {
  return <>{text.split("\n").map((line, i) => <React.Fragment key={i}>{i > 0 && "\n"}<Painted text={line} /></React.Fragment>)}</>;
}
