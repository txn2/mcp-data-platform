// Lines pasted into a list, each with what will happen to it (#3272).
import { isText, newRow, problemWith, textOf, type Row, type RowColumn } from "./rows";

/** Cuts a line into its values, or null when it is not such a line. */
export type Splitter = (line: string) => string[] | null;

export interface PastedLine {
  text: string;
  state: "new" | "change" | "same" | "no" | "heading";
  why?: string;
  /** The new row, or the values that go into the one that is there. */
  row?: Row;
  old?: Row;
  /** The columns the line has a value for. */
  given: string[];
}

const unquoted = (text: string) => text.trim().replace(/^"([\s\S]*)"$/, "$1").replace(/""/g, '"');
const cellsOf = (line: string) => line.split("\t").map(unquoted);

/** NAME=value, NAME: value, or both from a spreadsheet, with or without quotes. */
export const nameAndValue: Splitter = (line) => {
  const m = /^\s*(?:export\s+)?([\w .-]+?)\s*(?:=|:(?!\/\/)|\t)\s*(.*)$/.exec(line);
  return m && [m[1]!, m[2]!.trim().replace(/^(["'])(.*)\1$/, "$2")];
};
const oneValue: Splitter = (line) => [line.trim()];

const NAMES = /^(name|variable|key|setting|parameter)$/i;
const VALUES = /^(value|default)$/i;

interface Headings {
  /** The column of each cell, or "" for one the table does not have. */
  columns: string[];
  note: string;
}

const listed = (names: string[], word: string) => names.join(` ${word} `);

/** Whether the first line of a sheet names its columns. */
function areHeadings(columns: RowColumn[], cells: string[]): boolean {
  const isLabel = (x: string) => columns.some((c) => c.label.toLowerCase() === x.toLowerCase());
  const named = cells.filter(Boolean);
  const labels = named.filter(isLabel).length;
  if (labels > 1) return true;
  const known = named.every((x) => isLabel(x) || NAMES.test(x) || VALUES.test(x));
  if (known && named.length > 1) return labels === 1 || named.some((x) => VALUES.test(x));
  const first = cells[0] ?? "";
  return labels === 1 && cells.length > 2 && first.toLowerCase() === columns[0]!.label.toLowerCase() && first !== first.toUpperCase();
}

function readHeadings(columns: RowColumn[], cells: string[]): Headings {
  const [key, value] = columns;
  const map = cells.map((x) => columns.find((c) => c.label.toLowerCase() === x.toLowerCase())?.id ?? "");
  const readAs: string[] = [];
  const unknown = () => cells.map((x, i) => ({ x, i })).filter(({ x, i }) => x && !map[i]);
  const take = (column: RowColumn | undefined, found: { x: string; i: number } | undefined) => {
    if (!column || !found || map.includes(column.id)) return;
    map[found.i] = column.id;
    readAs.push(`“${found.x}” is read as ${column.label}`);
  };
  take(value, unknown().find(({ x }) => VALUES.test(x)));
  const names = unknown().filter(({ x }) => NAMES.test(x));
  // A name for the first column that we do not know is still the only one left.
  take(key, names.length === 1 ? names[0] : unknown().length === 1 ? unknown()[0] : undefined);
  const lost = unknown().map(({ x }) => x);
  const twice = cells.filter((_, i) => map[i] && map.indexOf(map[i]!) < i);
  const notes = [
    "Headings",
    ...readAs,
    ...(lost.length ? [`No column here is called ${listed(lost, "or")}, so ${lost.length > 1 ? "they are" : "it is"} left out`] : []),
    ...(twice.length ? [`${listed([...new Set(twice)], "and")} comes twice, and the first one counts`] : []),
  ];
  return { columns: map, note: notes.join(". ") };
}

interface Sheet {
  columns: string[];
  headings?: Headings;
}

/** Cells copied from a spreadsheet, for a table whose columns all hold text. */
function sheetOf(columns: RowColumn[], lines: string[]): Sheet | null {
  if (columns.length < 2 || !columns.every(isText) || !lines.some((l) => l.includes("\t"))) return null;
  const first = lines[0]!.includes("\t") ? cellsOf(lines[0]!) : [];
  if (!areHeadings(columns, first)) return { columns: columns.map((c) => c.id) };
  const headings = readHeadings(columns, first);
  return { columns: headings.columns, headings };
}

interface Values {
  /** By column. A column that is not here was not in the line. */
  values: Record<string, string>;
  why?: string;
}

function valuesOf(columns: RowColumn[], line: string, sheet: Sheet | null, split: Splitter): Values {
  const key = columns[0]!;
  if (sheet && line.includes("\t")) {
    if (!sheet.columns.includes(key.id)) return { values: {}, why: `The headings do not say which column is the name. Call it ${key.label}.` };
    const cells = cellsOf(line);
    if (cells.slice(sheet.columns.length).some(Boolean)) return { values: {}, why: `This line has ${cells.length} cells, and the table has ${sheet.columns.length} columns` };
    const values: Record<string, string> = {};
    sheet.columns.forEach((id, i) => {
      if (id && cells[i] !== undefined) values[id] ??= cells[i]!;
    });
    return { values };
  }
  const parts = split(line);
  if (!parts) return { values: {}, why: "Not a name and a value" };
  return { values: Object.fromEntries(columns.slice(0, parts.length).map((c, i) => [c.id, parts[i]!.trim()])) };
}

const sameText = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

/** What each pasted line would do, before anything is changed. Lines that start with # are skipped. */
export function readLines(columns: RowColumn[], rows: Row[], text: string, split: Splitter = oneValue): PastedLine[] {
  const key = columns[0]!;
  const lines = text.split(/\r?\n/).filter((l) => l.trim() && !/^\s*#/.test(l));
  if (!lines.length) return [];
  const sheet = sheetOf(columns, lines);
  const read = lines.map((line) => {
    const { values, why } = valuesOf(columns, line, sheet, split);
    const name = values[key.id] ?? "";
    return { line, values, why, name: key.fix && name ? key.fix(name) : name };
  });
  const wrongWith = ({ name, why }: (typeof read)[number], i: number): string => {
    if (why) return why;
    if (name && read.some((r, n) => n > i && sameText(r.name, name))) return "It comes again further down, and that one counts";
    return name ? problemWith(key, name) : "It has no name";
  };
  return read.map((r, i): PastedLine => {
    if (i === 0 && sheet?.headings) return { text: r.line, state: "heading", why: sheet.headings.note, given: [] };
    const why = wrongWith(r, i);
    if (why) return { text: r.line, state: "no", why, given: [] };
    const given = columns.slice(1).map((c) => c.id).filter((id) => r.values[id] !== undefined);
    const row = newRow(columns, [r.name, ...columns.slice(1).map((c) => r.values[c.id])]);
    const old = rows.find((x) => sameText(textOf(x, key.id), r.name));
    if (!old) return { text: r.line, state: "new", row, given };
    return { text: r.line, state: given.some((id) => old.cells[id] !== row.cells[id]) ? "change" : "same", row, old, given };
  });
}

/** The list with the lines in it, and what takes them out again without undoing anything done since. */
export function putLines(rows: Row[], lines: PastedLine[]): { rows: Row[]; undo: (now: Row[]) => Row[] } {
  const added = lines.filter((l) => l.state === "new").map((l) => l.row!);
  const changes = new Map(lines.filter((l) => l.state === "change").map((l) => [l.old!.id, l]));
  const swap = (all: Row[], from: "row" | "old", to: "row" | "old") => all.map((r) => {
    const line = changes.get(r.id);
    if (!line) return r;
    const cells = { ...r.cells };
    for (const id of line.given) if (cells[id] === line[from]!.cells[id]) cells[id] = line[to]!.cells[id]!;
    return { ...r, cells };
  });
  const ids = new Set(added.map((r) => r.id));
  return {
    rows: [...swap(rows, "old", "row"), ...added],
    undo: (now) => swap(now.filter((r) => !ids.has(r.id)), "row", "old"),
  };
}

/** Cells pasted into one row, from the column they were pasted in. Null when the table cannot take them. */
export function fillRow(columns: RowColumn[], row: Row, column: string, text: string): { cells: Row["cells"]; filled: number; left: number } | null {
  if (columns.length < 2 || !columns.every(isText) || !text.includes("\t")) return null;
  const from = columns.findIndex((c) => c.id === column);
  const values = cellsOf(text.replace(/[\r\n]+$/, ""));
  const into = columns.slice(from, from + values.length);
  const cells = { ...row.cells, ...Object.fromEntries(into.map((c, i) => [c.id, c.fix ? c.fix(values[i]!) : values[i]!])) };
  return { cells, filled: into.length, left: values.slice(into.length).filter(Boolean).length };
}
