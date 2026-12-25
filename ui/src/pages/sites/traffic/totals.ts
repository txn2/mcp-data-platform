import type { TrafficTotals } from "@/api/sites/traffic";

/** Answers that failed, without the ones turned away because there were too many at once. */
export const failedOf = (t: TrafficTotals) => Math.max(0, (t.classes["5xx"] ?? 0) - t.refused);
export const answeredOf = (t: TrafficTotals) => (t.classes["2xx"] ?? 0) + (t.classes.other ?? 0);
/** A time of nothing is no time. */
export const tookOf = (t: TrafficTotals | undefined, which: "p50_ms" | "p95_ms" | "p99_ms") => (t && t.requests > 0 ? (t[which] ?? null) : null);
