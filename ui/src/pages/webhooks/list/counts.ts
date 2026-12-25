import type { WebhookStatusOverview, WebhookVolumePoint } from "@/api/admin/types";
import type { TimeRange } from "@/lib/chartTime";
import { isOurs } from "../words";

// The numbers of a time, put together for the charts: the server counts by
// minutes or hours, and a chart shows a handful of bars.

export type StepSize = "five" | "hour" | "day";

const FIVE = 5 * 60_000;
export const stepOf = (range: TimeRange): StepSize => {
  if (range.key === "1h") return "five";
  return range.key === "24h" || (range.key === "own" && range.from === range.to) ? "hour" : "day";
};

/** The start of the step a moment is in, where the reader is. */
export function startOf(at: number, step: StepSize): number {
  if (step === "five") return Math.floor(at / FIVE) * FIVE;
  const d = new Date(at);
  if (step === "hour") d.setMinutes(0, 0, 0);
  else d.setHours(0, 0, 0, 0);
  return d.getTime();
}

function next(at: number, step: StepSize): number {
  if (step === "five") return at + FIVE;
  if (step === "hour") return at + 3_600_000;
  // A day the clocks change is not 24 hours long.
  const d = new Date(at);
  d.setDate(d.getDate() + 1);
  return d.getTime();
}

/** When each bar of the time starts. */
export function startsOf({ from, until }: Pick<WebhookStatusOverview, "from" | "until">, step: StepSize): number[] {
  const end = Date.parse(until);
  const starts: number[] = [];
  for (let at = startOf(Date.parse(from), step); at < end; at = next(at, step)) starts.push(at);
  return starts;
}

/** Puts a value for each point into the bar that it belongs to. null where nothing was measured. */
export function perStep<P extends { at: string }>(points: readonly P[], starts: readonly number[], step: StepSize, valueOf: (p: P) => number, join: (a: number, b: number) => number): (number | null)[] {
  const byStart = new Map<number, number>();
  for (const p of points) {
    const key = startOf(Date.parse(p.at), step);
    const was = byStart.get(key);
    byStart.set(key, was === undefined ? valueOf(p) : join(was, valueOf(p)));
  }
  return starts.map((at) => byStart.get(at) ?? null);
}

export const add = (a: number, b: number): number => a + b;
export const orNone = (values: (number | null)[]): number[] => values.map((v) => v ?? 0);

export type Fate = "accepted" | "refused" | "lost" | "check";

/** What became of a request. The setup check of a sender is neither accepted nor refused. */
export function fateOf(outcome: string): Fate {
  if (outcome === "accepted") return "accepted";
  if (outcome === "setup_check") return "check";
  return isOurs(outcome) ? "lost" : "refused";
}

export interface Sums { accepted: number; refused: number; lost: number }

export function sumsOf(volume: readonly WebhookVolumePoint[]): Sums {
  const sums: Record<Fate, number> = { accepted: 0, refused: 0, lost: 0, check: 0 };
  for (const p of volume) sums[fateOf(p.outcome)] += p.count;
  return sums;
}

/** The sum of the points under each name, the largest first. */
export function sumBy<P>(points: readonly P[], nameOf: (p: P) => string, valueOf: (p: P) => number): { key: string; value: number }[] {
  const sums = new Map<string, number>();
  for (const p of points) sums.set(nameOf(p), (sums.get(nameOf(p)) ?? 0) + valueOf(p));
  return [...sums].map(([key, value]) => ({ key, value })).sort((a, b) => b.value - a.value);
}

export interface Waited {
  /** The source that is timed: the chosen one, or the one with the most requests. */
  source: string;
  /** Others were timed too, and are not in these numbers. */
  more: boolean;
  half: number;
  most: number;
  slowest: number;
  count: number;
  /** The times are of the slowest step, since the server has none for the whole time. */
  worst: boolean;
}

/** How long senders waited for the answer. null: no request was timed. */
export function waitedOf(data: WebhookStatusOverview, range: TimeRange): Waited | null {
  const busiest = sumBy(data.history.ack, (p) => p.source, (p) => p.count);
  const source = busiest[0]?.key;
  if (source === undefined) return null;
  const points = data.history.ack.filter((p) => p.source === source);
  const status = data.sources.find((s) => s.name === source);
  const whole = { "1h": status?.ack_last_hour, "24h": status?.ack_last_day }[range.key as "1h" | "24h"];
  const about = { source, more: busiest.length > 1, count: busiest[0]!.value };
  if (whole?.count) return { ...about, half: whole.p50_ms, most: whole.p99_ms, slowest: whole.max_ms, worst: false };
  const largest = (of: "p50_ms" | "p99_ms" | "max_ms") => Math.max(...points.map((p) => p[of]));
  return { ...about, half: largest("p50_ms"), most: largest("p99_ms"), slowest: largest("max_ms"), worst: true };
}
