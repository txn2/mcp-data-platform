import * as React from "react";
import { ArrowDown, ArrowUp, CircleAlert, Plus, Search, X } from "lucide-react";

import { useFocusAfter } from "@/lib/boardFocus";
import { byToast, type Notify } from "@/lib/boardMoves";
import { filled, hasText, isBlank, isText, isTwin, moveRow, newRow, problemsIn, setCell, textOf, type Cell, type Row, type RowColumn, type RowProblems } from "@/lib/rows";
import { fillRow, putLines, type PastedLine, type Splitter } from "@/lib/rowsPaste";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { boxClass } from "./field";
import { FormContext } from "./form";
import { cellName, ReadCell, RowCell } from "./rows-cell";
import { AddSeveral } from "./rows-paste";

export interface RowsProps {
  /** What the list is: "Variables". */
  label: string;
  /** One of them, as it stands in a sentence: "variable". */
  one: string;
  /** Several of them. `one` with an s when left out. */
  many?: string;
  columns: RowColumn[];
  rows: Row[];
  onChange: (rows: Row[]) => void;
  /** The most rows it holds. */
  max?: number;
  /** The order matters, so rows can be moved. */
  ordered?: boolean;
  /** The first column may hold the same value twice. */
  repeats?: boolean;
  /** Cuts a typed or pasted line into its values, such as `nameAndValue`. */
  split?: Splitter;
  /** What a pasted line looks like: "Lines such as NAME=value". */
  pasteHelp?: string;
  /** Where a removed row is said, with Undo. The portal's own message when left out. */
  notify?: Notify;
  /** Why it cannot be changed: "Only an administrator can change this." */
  readOnly?: string;
}

const STEP = 50;
const SEARCH_OVER = 10;
const an = (word: string) => `${/^[aeio]/i.test(word) ? "an" : "a"} ${word}`;
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
const nameOf = (row: Row, columns: RowColumn[], i: number) => textOf(row, columns[0]!.id) || `row ${i + 1}`;

const TRACKS = { check: "84px", list: "140px" };
/** The columns' widths, for the headings and every row. */
const widths = (columns: RowColumn[], ordered: boolean, readOnly: boolean): React.CSSProperties => ({
  "--rows": columns.map((c) => (c.type === "check" || c.type === "list" ? TRACKS[c.type] : `minmax(0, ${c.weight ?? 1}fr)`)).join(" "),
  "--rows-end": readOnly ? "0" : ordered ? "100px" : "32px",
} as React.CSSProperties);
const LINE = "grid grid-cols-[22px_minmax(0,1fr)_auto] gap-2 px-2 py-1.5 md:grid-cols-[22px_var(--rows)_var(--rows-end)]";

/** What is looked for, how many are shown, and which mistakes have been said. */
interface Look {
  find: string;
  limit: number;
  /** The row typed in while something was looked for: it stays, also when it no longer fits. */
  keep: string;
  left: ReadonlySet<string>;
  /** Saving was tried, so everything that is wrong is said. */
  tried: boolean;
  /** The text "Add several" starts with, or null while it is closed. */
  pasting: string | null;
}
const LOOK: Look = { find: "", limit: STEP, keep: "", left: new Set(), tried: false, pasting: null };

/** A mistake is said once its field was left, or on saving. The same name twice is said on both rows at once. */
function saidIn(look: Look, row: Row, problems: RowProblems): RowProblems {
  const isSaid = (column: string, text: string) =>
    look.tried || look.left.has(`${column}:${row.id}`) || (isTwin(text) && [...look.left].some((x) => x.startsWith(`${column}:`)));
  return Object.fromEntries(Object.entries(problems).filter(([column, text]) => isSaid(column, text)));
}

/** Everything that changes the list. The state of one list, in one place. */
function useRows(props: RowsProps, box: React.RefObject<HTMLElement | null>) {
  const { columns, rows, onChange, max = Infinity, split, notify = byToast, repeats } = props;
  const [look, setLook] = React.useState(LOOK);
  const [said, setSaid] = React.useState({ text: "", n: 0 });
  const focus = useFocusAfter(box);
  const now = React.useRef(rows);
  now.current = rows;
  const key = columns[0]!;
  const texts = columns.filter(isText);
  const problems = problemsIn(columns, rows, repeats ? undefined : key.id);
  const see = (change: Partial<Look>) => setLook((l) => ({ ...l, ...change }));
  const full = rows.length >= max;

  const change = (row: Row, column: RowColumn, value: Cell) => {
    if (look.find) see({ keep: row.id });
    const parts = splitTyped(column, row, value);
    if (!parts) return onChange(setCell(rows, row.id, column.id, value));
    const fixed = key.fix ? key.fix(parts[0]!) : parts[0]!;
    onChange(setCell(setCell(rows, row.id, key.id, fixed), row.id, columns[1]!.id, parts[1]!));
    focus(cellName(columns[1]!.id, row.id));
  };
  /** NAME=value typed or pasted in the first column fills the second one too. */
  const splitTyped = (column: RowColumn, row: Row, value: Cell) => {
    if (!split || column !== key || !columns[1] || textOf(row, columns[1].id) || !/[=\t]/.test(String(value))) return null;
    const parts = split(String(value));
    return parts && parts.length > 1 ? parts : null;
  };
  const leave = (row: Row, column: RowColumn) => {
    const typed = textOf(row, column.id);
    const value = column.fix && typed ? column.fix(typed) : typed;
    const after = value === row.cells[column.id] ? rows : setCell(rows, row.id, column.id, value);
    if (after !== rows) onChange(after);
    const i = after.findIndex((r) => r.id === row.id);
    const wrong = problemsIn(columns, after, repeats ? undefined : key.id)[i]?.[column.id];
    const left = new Set(look.left);
    // A value that is only missing is not wrong before the rest of the row is typed.
    if (wrong && (value || columns.length === 1)) left.add(`${column.id}:${row.id}`);
    else left.delete(`${column.id}:${row.id}`);
    see({ left });
  };
  const addAt = (at: number) => {
    const row = newRow(columns);
    onChange([...rows.slice(0, at), row, ...rows.slice(at)]);
    see({ find: "", keep: "", limit: Math.max(look.limit, at + 1) });
    focus(cellName(key.id, row.id));
  };
  const goTo = (i: number, column: string) => {
    see({ find: "", keep: "", limit: Math.max(look.limit, i + 1) });
    focus(cellName(column, rows[i]!.id));
  };
  return {
    look, see, said, focus, problems, full, goTo, change, leave, texts,
    add: () => {
      const empty = rows.findIndex((r) => isBlank(columns, r));
      if (empty >= 0) goTo(empty, key.id);
      else addAt(rows.length);
    },
    /** Enter: the next value that is still empty, else a new row. */
    next: (row: Row, column: RowColumn) => {
      const i = rows.indexOf(row);
      if (isBlank(columns, row)) return;
      leave(row, column);
      const after = texts[texts.indexOf(column) + 1];
      if (after && (texts.length > 2 || !textOf(row, after.id))) return focus(cellName(after.id, row.id));
      const below = rows[i + 1];
      if (below && isBlank(columns, below)) return focus(cellName(key.id, below.id));
      if (full) return notify(`The list is full. The limit is ${max}`);
      addAt(i + 1);
    },
    /** Backspace in an empty row takes it away, and goes back to the one before it. */
    back: (row: Row) => {
      const i = rows.indexOf(row);
      const beside = rows[i - 1] ?? rows[i + 1]!;
      onChange(rows.filter((r) => r !== row));
      focus(cellName(texts[texts.length - 1]!.id, beside.id));
    },
    remove: (row: Row, beside: Row | undefined) => {
      const i = rows.indexOf(row);
      onChange(rows.filter((r) => r !== row));
      focus(beside ? `remove-${beside.id}` : look.find ? "find" : "add");
      setSaid((s) => ({ text: `Removed ${nameOf(row, columns, i)}`, n: s.n + 1 }));
      if (!isBlank(columns, row)) notify(`Removed ${nameOf(row, columns, i).slice(0, 60)}`, () => onChange([...now.current.slice(0, i), row, ...now.current.slice(i)]));
    },
    move: (row: Row, by: 1 | -1, back?: string) => {
      const after = moveRow(rows, row.id, by);
      if (after === rows) return;
      const at = after.findIndex((r) => r.id === row.id);
      onChange(after);
      setSaid((s) => ({ text: `Moved to position ${at + 1} of ${after.length}`, n: s.n + 1 }));
      const ends = at === 0 ? "down" : at === after.length - 1 ? "up" : null;
      focus(back ?? `${ends ?? (by < 0 ? "up" : "down")}-${row.id}`);
    },
    put: (lines: PastedLine[]) => {
      const { rows: after, undo } = putLines(filled(columns, rows), lines);
      const count = (state: PastedLine["state"], word: string) => {
        const n = lines.filter((l) => l.state === state).length;
        return n ? [`${n} ${word}`] : [];
      };
      onChange(after);
      see({ pasting: null, find: "", keep: "", limit: Math.max(look.limit, after.length) });
      focus("several");
      notify([...count("new", "added"), ...count("change", "changed")].join(", "), () => onChange(undo(now.current)));
    },
    /** Several lines open "Add several" with them in it. Cells from a spreadsheet fill the row. */
    paste: (e: React.ClipboardEvent, row: Row, column: RowColumn) => {
      const text = e.clipboardData.getData("text/plain");
      if (/\S.*\r?\n.*\S/s.test(text)) {
        e.preventDefault();
        if (isBlank(columns, row)) onChange(rows.filter((r) => r !== row));
        see({ pasting: text });
        return;
      }
      const cells = fillRow(columns, row, column.id, text);
      if (!cells) return;
      e.preventDefault();
      const before = row.cells;
      const swap = (all: Row[], values: Row["cells"]) => all.map((r) => (r.id === row.id ? { ...r, cells: values } : r));
      onChange(swap(rows, cells.cells));
      const rest = cells.left ? `. ${plural(cells.left, "cell", "cells")} had no column and ${cells.left > 1 ? "were" : "was"} skipped` : "";
      notify(`Filled ${plural(cells.filled, "column", "columns")}${rest}`, () => onChange(swap(now.current, before)));
    },
  };
}

type RowsState = ReturnType<typeof useRows>;

/** Lets the form check the list with its other fields, and go to what is wrong in it. */
function useInForm(label: string, state: RowsState, tooMany: string) {
  const id = React.useId();
  const form = React.useContext(FormContext);
  const at = state.problems.findIndex((p) => Object.keys(p).length > 0);
  const column = at < 0 ? "" : Object.keys(state.problems[at]!)[0]!;
  const latest = React.useRef({ problem: "", reveal: () => {} });
  React.useEffect(() => {
    latest.current = {
      problem: at < 0 ? tooMany : state.problems[at]![column]!,
      reveal: () => {
        state.see({ tried: true });
        // A row that is not on screen has to be drawn first.
        if (at >= 0 && !document.getElementById(id)) state.goTo(at, column);
      },
    };
  });
  React.useEffect(() => form?.register(id, { label, problem: () => latest.current.problem, reveal: () => latest.current.reveal() }), [form, id, label]);
  return { id, at, column };
}

function Ends({ row, i, name, count, ordered, state, beside }: { row: Row; i: number; name: string; count: number; ordered?: boolean; state: RowsState; beside?: Row }) {
  const stuck = state.look.find ? "Show all to change the order." : undefined;
  return (
    <div className="flex justify-end gap-0.5 max-md:flex-col max-md:justify-start">
      {ordered && (
        <>
          <IconButton label={`Move up: ${name}`} data-focus={`up-${row.id}`} reason={i === 0 ? "Already first." : stuck} onClick={() => state.move(row, -1)}><ArrowUp aria-hidden /></IconButton>
          <IconButton label={`Move down: ${name}`} data-focus={`down-${row.id}`} reason={i === count - 1 ? "Already last." : stuck} onClick={() => state.move(row, 1)}><ArrowDown aria-hidden /></IconButton>
        </>
      )}
      <IconButton label={`Remove ${name}`} data-focus={`remove-${row.id}`} onClick={() => state.remove(row, beside)}><X aria-hidden /></IconButton>
    </div>
  );
}

function keysFor({ columns, rows, ordered }: RowsProps, state: RowsState, row: Row, column: RowColumn) {
  /** What a key does here, or nothing when it only types. */
  const doing = (e: React.KeyboardEvent): (() => void) | undefined => {
    const move = (by: 1 | -1) => (ordered && e.altKey && !state.look.find ? () => state.move(row, by, cellName(column.id, row.id)) : undefined);
    switch (e.key) {
      case "Enter":
        // With Ctrl it saves the form, and while a word is composed it ends the word.
        return e.metaKey || e.ctrlKey || e.nativeEvent.isComposing ? undefined : () => state.next(row, column);
      case "Backspace":
        return canGoBack(e) ? () => state.back(row) : undefined;
      case "ArrowUp":
        return move(-1);
      case "ArrowDown":
        return move(1);
      default:
        return undefined;
    }
  };
  const canGoBack = (e: React.KeyboardEvent) => !e.repeat && column === columns[0] && isBlank(columns, row) && rows.length > 1;
  return (e: React.KeyboardEvent<HTMLInputElement>) => {
    const act = doing(e);
    if (!act) return;
    e.preventDefault();
    act();
  };
}

function Head({ columns }: { columns: RowColumn[] }) {
  return (
    <div aria-hidden className={cn(LINE, "text-xs font-semibold text-muted-foreground max-md:hidden")}>
      <span />{columns.map((c) => <span key={c.id}>{c.label}</span>)}
    </div>
  );
}

function List({ props, state, first }: { props: RowsProps; state: RowsState; first: { id: string; at: number; column: string } }) {
  const { columns, rows, ordered = false, readOnly, one, many = `${one}s` } = props;
  const { look } = state;
  const fits = rows.map((row, i) => ({ row, i })).filter(({ row }) => !look.find.trim() || row.id === look.keep || hasText(columns, row, look.find));
  const shown = fits.slice(0, look.limit);
  const left = fits.length - shown.length;
  return (
    <div className="rounded-lg border bg-card" style={widths(columns, ordered, Boolean(readOnly))}>
      <Head columns={columns} />
      <ol className="max-md:[&>li:first-child]:border-t-0">
        {shown.map(({ row, i }, n) => {
          const name = nameOf(row, columns, i);
          const said = saidIn(look, row, state.problems[i]!);
          return (
            <li key={row.id} className={cn(LINE, "items-start border-t")}>
              <span className={cn("text-right text-xs text-muted-foreground tabular-nums max-md:pt-0.5", readOnly ? "pt-2" : "pt-2.5")}>{i + 1}</span>
              <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2 md:contents">
                {columns.map((column) => (readOnly
                  ? <ReadCell key={column.id} column={column} row={row} />
                  : <RowCell
                      key={column.id}
                      column={column}
                      row={row}
                      number={i + 1}
                      name={name}
                      id={i === first.at && column.id === first.column ? first.id : undefined}
                      problem={said[column.id]}
                      onChange={(value) => state.change(row, column, value)}
                      onLeave={() => state.leave(row, column)}
                      onKeyDown={keysFor(props, state, row, column)}
                      onPaste={(e) => state.paste(e, row, column)}
                    />))}
              </div>
              {!readOnly && <Ends row={row} i={i} name={name} count={rows.length} ordered={ordered} state={state} beside={(shown[n + 1] ?? shown[n - 1])?.row} />}
            </li>
          );
        })}
      </ol>
      {fits.length === 0 && <p className="border-t px-3 py-4 text-muted-foreground wrap-anywhere">No {many} match “{look.find.slice(0, 60)}”. <Button type="button" variant="link" className="px-1" onClick={() => { state.see({ find: "" }); state.focus("find"); }}>Show all</Button></p>}
      {left > 0 && (
        <div className="border-t px-3 py-2">
          <Button type="button" variant="outline" onClick={() => { state.see({ limit: look.limit + STEP }); state.focus(cellName(columns[0]!.id, fits[look.limit]!.row.id)); }}>
            Show {Math.min(STEP, left)} more{left > STEP && ` (${left} remaining)`}
          </Button>
        </div>
      )}
    </div>
  );
}

function Finder({ props, state, many }: { props: RowsProps; state: RowsState; many: string }) {
  const { columns, rows, one, ordered } = props;
  const { find } = state.look;
  const count = filled(columns, rows).length;
  if (count <= SEARCH_OVER && !find) return null;
  const found = rows.filter((r) => hasText(columns, r, find)).length;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <div className="relative min-w-50 flex-1">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
        <input
          type="search"
          data-focus="find"
          className={cn(boxClass, "pl-8.5")}
          placeholder={`Search ${many}`}
          aria-label={`Search ${many}`}
          value={find}
          onChange={(e) => state.see({ find: e.target.value, limit: STEP, keep: "" })}
          onKeyDown={(e) => {
            if (e.key === "Enter") e.preventDefault();
            if (e.key !== "Escape" || !find) return;
            e.preventDefault();
            e.stopPropagation();
            state.see({ find: "", keep: "" });
          }}
        />
      </div>
      <span role="status" className="text-xs text-muted-foreground">
        {find ? `${found} of ${rows.length}${ordered ? ". Show all to change the order" : ""}` : plural(count, one, many)}
      </span>
    </div>
  );
}

/** What has to change before it can be saved, once saving was tried. */
function Wrong({ state, first, tooMany }: { state: RowsState; first: { at: number; column: string }; tooMany: string }) {
  const wrong = state.problems.filter((p) => Object.keys(p).length > 0).length;
  if (!tooMany && !(state.look.tried && wrong)) return null;
  return (
    <div role="alert" className="flex items-start gap-2 rounded-md bg-error-surface p-3">
      <CircleAlert className="mt-0.5 size-4 shrink-0 text-destructive" aria-hidden />
      <div className="min-w-0">
        {tooMany && <p>{tooMany}</p>}
        {state.look.tried && wrong > 0 && (
          <p><b>{plural(wrong, "row needs", "rows need")} attention before you can save</b> <Button type="button" variant="link" className="px-1 md:h-auto" onClick={() => state.goTo(first.at, first.column)}>Go to the first</Button></p>
        )}
      </div>
    </div>
  );
}

function Foot({ props, state }: { props: RowsProps; state: RowsState }) {
  const { columns, rows, one, max } = props;
  const count = filled(columns, rows).length;
  const reason = state.full ? `The list can have up to ${max}.` : undefined;
  const near = max !== undefined && count > max * 0.8;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" variant="outline" data-focus="add" reason={reason} onClick={state.add}><Plus aria-hidden />Add {an(one)}</Button>
      <Button type="button" variant="outline" data-focus="several" reason={reason} onClick={() => state.see({ pasting: "" })}>Add several</Button>
      {state.full
        ? <span className="text-xs text-muted-foreground">The list is full. The limit is {max}.</span>
        : near && <span className="text-xs text-muted-foreground">{count} of {max}</span>}
    </div>
  );
}

/** A list the person writes themselves, one row at a time or pasted. In a
 * `Form` it is checked with the other fields; save what `filled` leaves. */
export function Rows(props: RowsProps) {
  const { label, columns, rows, one, many = `${one}s`, max, split, pasteHelp, readOnly } = props;
  const box = React.useRef<HTMLDivElement>(null);
  const state = useRows(props, box);
  const over = max === undefined ? 0 : filled(columns, rows).length - max;
  const tooMany = over > 0 ? `The list can have up to ${max}. Remove ${over} to save.` : "";
  const first = useInForm(label, state, tooMany);
  return (
    <div ref={box} role="group" aria-label={label} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <p className="sr-only" role="status"><span key={state.said.n}>{state.said.text}</span></p>
      <Wrong state={state} first={first} tooMany={tooMany} />
      <Finder props={props} state={state} many={many} />
      {rows.length > 0
        ? <List props={props} state={state} first={first} />
        : <p className="rounded-lg border bg-card px-3.5 py-5 text-muted-foreground">No {many} yet.{!readOnly && " Add one or paste a list."}</p>}
      {readOnly ? <p className="text-xs text-muted-foreground">{readOnly}</p> : <Foot props={props} state={state} />}
      {state.look.pasting !== null && (
        <AddSeveral
          columns={columns}
          rows={filled(columns, rows)}
          one={one}
          many={many}
          max={max}
          split={split}
          help={pasteHelp}
          start={state.look.pasting}
          onClose={() => { state.see({ pasting: null }); state.focus("several"); }}
          onAdd={state.put}
        />
      )}
    </div>
  );
}
