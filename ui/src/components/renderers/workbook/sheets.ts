/**
 * The workbook viewer's half of the content route's `?sheets=1` read (#2952):
 * the JSON it answers, the URL that asks for it, and the turning of one page of
 * a sheet into the columns and rows the shared table draws.
 *
 * The field names are internal/xlsxread's Sheet, Row and Comment and
 * internal/blobsheets' SheetsResponse, SheetPage and sheetsError.
 */

/** A comment on one cell. */
export interface SheetComment {
  cell: string;
  row: number;
  col: number;
  author?: string;
  text: string;
}

/** One sheet as the workbook lists it. */
export interface SheetInfo {
  name: string;
  hidden: boolean;
  /** The number of the last row holding a value. */
  rows: number;
  /** The number of the last column holding a value. */
  columns: number;
  /** The row a table's header most likely is, 0 when none stands out. */
  header_row: number;
  comments: SheetComment[] | null;
}

/** One row holding a value, numbered as the sheet numbers it. */
export interface SheetRow {
  n: number;
  cells: string[];
}

/** Rows of one sheet from one row. */
export interface SheetPage {
  sheet: string;
  from: number;
  rows: SheetRow[];
  has_more: boolean;
  /** The row the next page starts from, 0 when none remains. */
  next: number;
}

export interface SheetsResponse {
  sheets: SheetInfo[];
  page?: SheetPage;
}

/** A 404 (no such sheet, with the sheets there are) or a 422 (cannot be read). */
export interface SheetsError {
  error: string;
  sheets?: string[];
}

/**
 * Rows asked for at once. The server reads up to 1000; the shared table draws
 * at most MAX_DISPLAY_ROWS, so a page is that many and nothing fetched is
 * left undrawn.
 */
export const PAGE_ROWS = 500;

/** The `?sheets=1` URL for one page of one sheet, on any content route. */
export function sheetsURL(contentUrl: string, sheet: string, row: number, rows: number): string {
  const q = new URLSearchParams({ sheets: "1" });
  // No sheet named is the first visible one, which is how the list is read.
  if (sheet) q.set("sheet", sheet);
  q.set("row", String(row));
  q.set("rows", String(rows));
  return `${contentUrl}${contentUrl.includes("?") ? "&" : "?"}${q.toString()}`;
}

/** Visible sheets in workbook order, then the hidden ones. */
export function tabOrder(sheets: SheetInfo[]): SheetInfo[] {
  return [...sheets.filter((s) => !s.hidden), ...sheets.filter((s) => s.hidden)];
}

/** A column's letter as Excel names it: 1 is A, 27 is AA. */
export function columnLetter(col: number): string {
  let out = "";
  for (let n = col; n > 0; n = Math.floor((n - 1) / 26)) {
    out = String.fromCharCode(65 + ((n - 1) % 26)) + out;
  }
  return out;
}

/** The row-number column, keyed apart from any header a sheet holds. */
export const ROW_NUMBER = "#";
/** The column a sheet's comments are read in, when it has any. */
export const COMMENTS = "Comments";

export interface Grid {
  columns: string[];
  rows: Record<string, unknown>[];
}

/**
 * The table for one page. With a header, the columns are named by the header
 * row's cells and the rows at and above it (the header and any title) are left
 * out of the body; without one they are named by their letters. A name a
 * header repeats or leaves empty is told apart by its letter, since the table
 * keys a row's values by column name.
 */
export function gridOf(sheet: SheetInfo, page: SheetRow[], header: string[] | null): Grid {
  const width = Math.max(sheet.columns, ...page.map((r) => r.cells.length), 0);
  const names = columnNames(width, header);
  const notes = commentsByRow(sheet.comments ?? []);
  const body = header && sheet.header_row > 0 ? page.filter((r) => r.n > sheet.header_row) : page;
  const rows = body.map((r) => {
    const row: Record<string, unknown> = { [ROW_NUMBER]: r.n };
    names.forEach((name, i) => {
      row[name] = r.cells[i] ?? "";
    });
    if (notes.size > 0) row[COMMENTS] = (notes.get(r.n) ?? []).join("\n");
    return row;
  });
  return { columns: [ROW_NUMBER, ...names, ...(notes.size > 0 ? [COMMENTS] : [])], rows };
}

/** The name of each of `width` columns, by the header's cell or the letter. */
function columnNames(width: number, header: string[] | null): string[] {
  const taken = new Set<string>([ROW_NUMBER, COMMENTS]);
  const names: string[] = [];
  for (let c = 1; c <= width; c++) {
    const letter = columnLetter(c);
    const cell = header ? (header[c - 1] ?? "").trim() : "";
    let name = cell || letter;
    if (taken.has(name)) name = `${name} (${letter})`;
    taken.add(name);
    names.push(name);
  }
  return names;
}

/** Each row's comments, as "C5 · author: text" lines. */
function commentsByRow(comments: SheetComment[]): Map<number, string[]> {
  const notes = new Map<number, string[]>();
  for (const cm of comments) {
    const line = `${cm.cell}${cm.author ? ` · ${cm.author}` : ""}: ${cm.text}`;
    notes.set(cm.row, [...(notes.get(cm.row) ?? []), line]);
  }
  return notes;
}

/**
 * The sentence a refusal is shown as. The size refusal arrives wrapped as
 * "past the <what> limit: <sentence>"; the sentence leads and the limit
 * follows it.
 */
export function refusalSentence(error: string): string {
  const m = /^past the (.+?) limit: (.+)$/.exec(error);
  let s = m ? `${m[2]} (past the ${m[1]} limit)` : error;
  s = s.charAt(0).toUpperCase() + s.slice(1);
  return /[.!?]$/.test(s) ? s : `${s}.`;
}
