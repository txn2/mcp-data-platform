import type { TimelineKind, TimelineMarks, TimelineQuery } from "@/api/portal/hooks/projectTimeline";
import { LANES, after, cluster, lane, type Cluster } from "./timelineState";
import { spanLabel } from "./timelineWords";

// What the drawing holds (#3159): one row for each kind with changes, and the
// marks in it, worked out from what the server counted for the reader.

/** What a mark opens to: the entries of one kind over a moment or a day. */
export interface Opened {
  key: string;
  title: string;
  count: number;
  query: Pick<TimelineQuery, "from" | "to" | "kinds" | "actions">;
}

export interface ChartMark {
  key: string;
  row: number;
  x: number;
  shape: "one" | "several" | "rollback" | "failed";
  count: number;
  label: string;
  opens: Opened;
}

/** The kinds drawn: those with a change in the range, and Automations where one ran. */
export function rowsOf(marks: TimelineMarks): TimelineKind[] {
  const held = new Set<TimelineKind>(marks.lanes.map((l) => l.kind));
  if (marks.days.length > 0) held.add("automation");
  return LANES.map((l) => l.kind).filter((k) => held.has(k));
}

function shapeOf(c: Cluster): ChartMark["shape"] {
  if (c.count > 1) return "several";
  return c.rolledBack > 0 ? "rollback" : "one";
}

function changeMark(kind: TimelineKind, row: number, c: Cluster): ChartMark {
  const shape = shapeOf(c);
  const { label } = lane(kind);
  const when = spanLabel(c.from, c.to);
  const key = `${kind}:${c.from}:${c.to}`;
  const what = { one: "1 change", rollback: "rollback", several: `${c.count} changes`, failed: "" }[shape];
  return {
    key,
    row,
    x: c.x,
    shape,
    count: c.count,
    label: `${label}, ${when}: ${what}`,
    opens: {
      key,
      title: shape === "rollback" ? "Rollback" : `${label}, ${when}`,
      count: c.count,
      query: { from: c.from, to: after(c.to), kinds: [kind], actions: kind === "automation" ? ["saved"] : [] },
    },
  };
}

/** dayOpened is the runs of the day that holds at. */
export function dayOpened(marks: TimelineMarks, at: number): Opened | undefined {
  const day = marks.days.find((d) => Date.parse(d.from) <= at && at < Date.parse(d.to));
  if (!day) return undefined;
  return {
    key: `runs:${day.from}`,
    title: `${lane("automation").label}, ${spanLabel(day.from, day.from)}`,
    count: day.runs,
    query: { from: day.from, to: day.to, kinds: ["automation"], actions: ["ran"] },
  };
}

// Two marks nearer than this, in pixels, would overlap.
const APART = 27;

/** marksOf is every mark of the drawing, row by row and earliest first. */
export function marksOf(marks: TimelineMarks, rows: TimelineKind[], x: (at: number) => number, [left, right]: [number, number]): ChartMark[] {
  return rows.flatMap((kind, row) => {
    const changes = cluster(marks.lanes.find((l) => l.kind === kind)?.marks ?? [], x, APART).map((c) => changeMark(kind, row, c));
    const failed = kind === "automation" ? marks.failures.map((f) => failedMark(marks, row, f, x(Date.parse(f)))) : [];
    return [...changes, ...failed.filter((m) => m !== null)].filter((m) => m.x >= left && m.x <= right).sort((a, b) => a.x - b.x);
  });
}

function failedMark(marks: TimelineMarks, row: number, at: string, x: number): ChartMark | null {
  const opens = dayOpened(marks, Date.parse(at));
  return opens ? { key: `failed:${at}`, row, x, shape: "failed", count: 1, label: `Automations, ${spanLabel(at, at)}: failed run`, opens } : null;
}

const nearest = (marks: ChartMark[], x: number) => marks.reduce<ChartMark | undefined>((best, m) => (!best || Math.abs(m.x - x) < Math.abs(best.x - x) ? m : best), undefined);

/** step is the mark an arrow key moves to: along the row, or to the nearest one of the next row that has any. */
export function step(marks: ChartMark[], from: ChartMark, key: string): ChartMark | undefined {
  if (key === "ArrowLeft" || key === "ArrowRight") {
    const row = marks.filter((m) => m.row === from.row);
    return row[row.findIndex((m) => m.key === from.key) + (key === "ArrowLeft" ? -1 : 1)];
  }
  const past = key === "ArrowUp" ? marks.filter((m) => m.row < from.row) : marks.filter((m) => m.row > from.row);
  const rows = past.map((m) => m.row);
  const next = key === "ArrowUp" ? Math.max(...rows) : Math.min(...rows);
  return nearest(
    past.filter((m) => m.row === next),
    from.x,
  );
}
