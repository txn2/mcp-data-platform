// A list that a person writes: names and values, sites, questions (#3272).

export interface RowOption {
  value: string;
  label: string;
}

export interface RowColumn {
  id: string;
  label: string;
  /** "text" when left out. */
  type?: "text" | "list" | "check";
  placeholder?: string;
  /** A value a person copies letter by letter. */
  code?: boolean;
  /** How much of the width it takes beside the others. */
  weight?: number;
  required?: boolean;
  /** The most characters it holds. */
  max?: number;
  /** The choices of a list. The first one is what a new row has. */
  options?: RowOption[];
  /** Puts right what can only be meant one way, such as capitals. */
  fix?: (value: string) => string;
  /** What is wrong with a value, or "". */
  check?: (value: string) => string;
  /** What an empty value means to a reader, "Empty" when left out. */
  empty?: string;
}

export type Cell = string | boolean;

export interface Row {
  id: string;
  cells: Record<string, Cell>;
}

const START: Record<NonNullable<RowColumn["type"]>, (column: RowColumn) => Cell> = {
  text: () => "",
  list: (column) => column.options?.[0]?.value ?? "",
  check: () => false,
};

let made = 0;

export function newRow(columns: RowColumn[], values: (Cell | undefined)[] = []): Row {
  made += 1;
  return { id: `new-${made}`, cells: Object.fromEntries(columns.map((c, i) => [c.id, values[i] ?? START[c.type ?? "text"](c)])) };
}

export const textOf = (row: Row, column: string): string => String(row.cells[column] ?? "").trim();
export const isText = (column: RowColumn) => (column.type ?? "text") === "text";
export const isBlank = (columns: RowColumn[], row: Row) => columns.every((c) => !isText(c) || !textOf(row, c.id));

/** The rows to save: the ones nothing was typed in are left out. */
export const filled = (columns: RowColumn[], rows: Row[]) => rows.filter((r) => !isBlank(columns, r));

const length = (text: string) => [...text].length;
const same = (text: string) => text.toLowerCase();

/** What is wrong with one value on its own, or "". */
export function problemWith(column: RowColumn, value: string): string {
  if (!value) return column.required ? `Type the ${column.label.toLowerCase()}, or remove the row.` : "";
  const wrong = column.check?.(value);
  if (wrong) return wrong;
  const over = column.max === undefined ? 0 : length(value) - column.max;
  return over > 0 ? `Up to ${column.max} characters. Take out ${over}.` : "";
}

export type RowProblems = Record<string, string>;

/** What is wrong in each row, by column. `unique` is the column in which nothing can stand twice. */
export function problemsIn(columns: RowColumn[], rows: Row[], unique?: string): RowProblems[] {
  const places = new Map<string, number[]>();
  if (unique) {
    rows.forEach((r, i) => {
      const value = same(textOf(r, unique));
      if (value) places.set(value, [...(places.get(value) ?? []), i]);
    });
  }
  const label = columns.find((c) => c.id === unique)?.label.toLowerCase();
  return rows.map((row, i) => {
    if (isBlank(columns, row)) return {};
    const found: RowProblems = {};
    for (const c of columns.filter(isText)) {
      const wrong = problemWith(c, textOf(row, c.id));
      if (wrong) found[c.id] = wrong;
    }
    const twin = unique && (places.get(same(textOf(row, unique))) ?? []).find((n) => n !== i);
    if (unique && typeof twin === "number") found[unique] ??= `Row ${twin + 1} has the same ${label}. Change one of them, or remove one.`;
    return found;
  });
}

export const isTwin = (problem: string) => /^Row \d+ has the same/.test(problem);

export function moveRow(rows: Row[], id: string, by: 1 | -1): Row[] {
  const from = rows.findIndex((r) => r.id === id);
  const to = from + by;
  if (from < 0 || to < 0 || to >= rows.length) return rows;
  const moved = [...rows];
  [moved[from], moved[to]] = [moved[to]!, moved[from]!];
  return moved;
}

export const setCell = (rows: Row[], id: string, column: string, value: Cell): Row[] =>
  rows.map((r) => (r.id === id ? { ...r, cells: { ...r.cells, [column]: value } } : r));

export const hasText = (columns: RowColumn[], row: Row, text: string) =>
  columns.some((c) => isText(c) && same(textOf(row, c.id)).includes(same(text.trim())));
