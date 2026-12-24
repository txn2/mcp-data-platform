import Papa from "papaparse";
import { EXTRA, listed, unevenRows, type Row } from "@/lib/fileRows";
import { columnNames } from "./workbook/sheets";

/** The lines of a CSV file, each as its values. Empty lines are left out. */
export function csvLines(content: string, delimiter: "," | "\t"): string[][] {
  return Papa.parse<string[]>(content, { skipEmptyLines: true, delimiter }).data;
}

const filled = (line: string[]) => line.filter((v) => v.trim() !== "").length;

/** Looked at for a header: a title over the table is at its top. */
const TOP = 20;

/**
 * The line that names the columns, counted from 1. An export may write a title
 * or two over it, each one value on a line of its own.
 */
export function headerLine(lines: string[][]): number {
  const at = lines.slice(0, TOP).findIndex((l) => filled(l) > 1);
  return at === -1 ? 1 : at + 1;
}

export interface CsvTable {
  columns: string[];
  rows: Row[];
  /** What a reader must know of its shape. */
  uneven: string;
  /** The lines over the header, when they are titles. */
  titles: string[];
}

/** The table a file makes, with or without a line that names its columns. */
export function csvTable(lines: string[][], header: number | null): CsvTable {
  const names = header === null ? null : lines[header - 1]!;
  const body = header === null ? lines : lines.slice(header);
  // With names the header says how many columns there are, without them the longest line does.
  const width = names ? names.length : body.reduce((n, l) => Math.max(n, l.length), 0);
  const columns = columnNames(width, names);
  const short: number[] = [];
  const long: { row: number; extra: number }[] = [];
  const rows = body.map((line, i) => {
    const row: Row = {};
    columns.forEach((c, j) => {
      if (j < line.length) row[c] = line[j];
    });
    if (line.length < width) short.push(i + 1);
    if (line.length > width) {
      long.push({ row: i + 1, extra: line.length - width });
      Object.defineProperty(row, EXTRA, { value: line.slice(width) });
    }
    return row;
  });
  return {
    columns,
    rows,
    uneven: names ? unevenRows(short, long) : "",
    titles: header === null ? [] : lines.slice(0, header - 1).map((l) => l.find((v) => v.trim() !== "") ?? "").filter(Boolean),
  };
}

/** "The first 2 rows are titles: “…” and “…”. The column names are in row 3." */
export function titleNote(titles: string[], header: number): string {
  if (titles.length === 0) return "";
  if (titles.length > 3) return `The first ${titles.length} rows are titles. The column names are in row ${header}.`;
  const quoted = listed(titles.map((t) => `“${t}”`));
  const which = titles.length === 1 ? "The first row is a title" : `The first ${titles.length} rows are titles`;
  return `${which}: ${quoted}. The column names are in row ${header}.`;
}
