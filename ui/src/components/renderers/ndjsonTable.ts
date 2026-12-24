import type { JsonValue } from "./json/model";

/** The most records shown. The rest is in the download. */
export const MAX_RECORDS = 5000;

export interface Record_ {
  line: number;
  raw: string;
  value: JsonValue | null;
  error: string | null;
}

/** What the Table view is drawn from, and whether it is the view to open on. */
export interface NdjsonTable {
  columns: string[];
  rows: Record<string, unknown>[];
  /** The line each row stands on. */
  lines: number[];
  /** True when the records read as one table: see tableOf. */
  tabular: boolean;
  /** Lines that are not a JSON object, so they have no row in the table. */
  skipped: number[];
}

/**
 * The share of the columns a record has to carry, on average, for the file to
 * open as a table. An export's records carry every column; an event log's
 * records carry a few keys each out of a wide union, and read better as
 * records.
 */
const TABULAR_COVERAGE = 0.6;

/**
 * Builds the Table view: the union of every object record's keys, in the order
 * first seen, matched without regard to case the way a table registered over
 * the file matches them (tablejsonl), and shown as first spelled.
 *
 * The file opens as a table when every line is an object, no line failed to
 * parse, no value nests deeper than one level (a record of scalars, or of
 * scalars and flat lists or objects), and the records carry most of the
 * columns between them. Anything else opens on Records.
 */
export function tableOf(records: Record_[]): NdjsonTable {
  const columns = new ColumnSet();
  const rows: Record<string, unknown>[] = [];
  const lines: number[] = [];
  const skipped: number[] = [];
  let allObjects = records.length > 0;
  let shallow = true;
  let carried = 0;
  for (const rec of records) {
    const obj = rec.error ? null : asObject(rec.value);
    if (!obj) {
      allObjects = false;
      skipped.push(rec.line);
      continue;
    }
    const row = columns.row(obj);
    shallow = shallow && Object.values(row).every((v) => depth(v) <= 1);
    carried += Object.keys(row).length;
    rows.push(row);
    lines.push(rec.line);
  }
  const width = columns.names.length;
  const coverage = rows.length > 0 && width > 0 ? carried / (rows.length * width) : 0;
  return {
    columns: columns.names,
    rows,
    lines,
    tabular: allObjects && shallow && coverage >= TABULAR_COVERAGE,
    skipped,
  };
}

/** The union of the records' keys, matched without regard to case, in first-seen order. */
class ColumnSet {
  names: string[] = [];
  private byLower = new Map<string, string>();

  /** Keys a record by the column each key belongs to, adding the columns it is the first to name. */
  row(obj: Record<string, JsonValue>): Record<string, unknown> {
    const row: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(obj)) {
      const lower = key.toLowerCase();
      let name = this.byLower.get(lower);
      if (name === undefined) {
        name = key;
        this.byLower.set(lower, key);
        this.names.push(key);
      }
      row[name] = value;
    }
    return row;
  }
}

function asObject(value: JsonValue | null): Record<string, JsonValue> | null {
  if (value === null || typeof value !== "object" || Array.isArray(value)) return null;
  return value as Record<string, JsonValue>;
}

/** How deeply a value nests: 0 for a scalar, 1 for a list or object of scalars. */
function depth(value: unknown): number {
  if (value === null || typeof value !== "object") return 0;
  const children = Array.isArray(value) ? value : Object.values(value as Record<string, unknown>);
  let deepest = 0;
  for (const child of children) {
    deepest = Math.max(deepest, depth(child));
    if (deepest > 1) break;
  }
  return deepest + 1;
}

export function parseRecords(content: string): { records: Record_[]; truncated: boolean } {
  const lines = content.split("\n");
  const records: Record_[] = [];
  let truncated = false;

  for (let i = 0; i < lines.length; i++) {
    const raw = (lines[i] ?? "").trim();
    if (raw === "") continue;
    if (records.length >= MAX_RECORDS) {
      truncated = true;
      break;
    }
    try {
      records.push({ line: i + 1, raw, value: JSON.parse(raw) as JsonValue, error: null });
    } catch (err) {
      records.push({
        line: i + 1,
        raw,
        value: null,
        error: err instanceof Error ? err.message : "Invalid JSON on this line",
      });
    }
  }
  return { records, truncated };
}
