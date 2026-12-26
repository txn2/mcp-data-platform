import { http, HttpResponse } from "msw";

import type { TrafficStep, TrafficTotals } from "@/api/sites/traffic";
import { openEnvironments, type MockSite } from "../../data/siteStore";
import { problem } from "../answers";
import { forSite, search, SITES_BASE } from "./about";

// The numbers of a site (#3395), made so that the same time gives the same ones.

/** localStorage["mock-traffic"] is "off", "failing", "slow", "gap" or "new". */
const mode = () => globalThis.localStorage?.getItem("mock-traffic");

const HOUR = 3_600_000;
const DAY = 24 * HOUR;
const SPANS: Record<string, [length: number, step: number]> = { "1h": [HOUR, 5 * 60_000], "24h": [DAY, HOUR], "7d": [7 * DAY, 6 * HOUR], "30d": [30 * DAY, DAY] };
const KEPT = 90;

const none = (): TrafficTotals => ({ requests: 0, classes: { "2xx": 0, "3xx": 0, "4xx": 0, "5xx": 0, other: 0 }, cached: 0, refused: 0 });
/** Quiet at night, busy in the afternoon. */
const busy = (at: number) => 0.35 + 0.65 * Math.max(0, Math.sin(((new Date(at).getHours() - 6) / 24) * Math.PI * 2)) + ((at / 60_000) % 7) / 40;

function totals(requests: number, fail: number, slow: number): TrafficTotals {
  if (requests <= 0) return none();
  const share = (part: number) => Math.round(requests * part);
  const [moved, missing, failed] = [share(0.045), share(0.05), share(fail)];
  const refused = share(0.0004);
  return { requests, classes: { "2xx": requests - moved - missing - failed - refused, "3xx": moved, "4xx": missing, "5xx": failed + refused, other: 0 }, cached: share(0.71), refused, p50_ms: 44 * slow, p95_ms: 210 * slow, p99_ms: 840 * slow };
}

const add = (all: TrafficTotals[]): TrafficTotals => all.reduce((a, b) => ({
  requests: a.requests + b.requests, cached: a.cached + b.cached, refused: a.refused + b.refused,
  classes: Object.fromEntries((["2xx", "3xx", "4xx", "5xx", "other"] as const).map((k) => [k, (a.classes[k] ?? 0) + (b.classes[k] ?? 0)])),
  p50_ms: b.p50_ms ?? a.p50_ms, p95_ms: b.p95_ms ?? a.p95_ms, p99_ms: b.p99_ms ?? a.p99_ms,
}), none());

function timeOf(q: URLSearchParams): { from: number; to: number; step: number } | string {
  if (!q.get("from")) {
    const [length, step] = SPANS[q.get("range") ?? "24h"] ?? SPANS["24h"]!;
    const to = Math.floor(Date.now() / step) * step + step;
    return { from: to - length, to, step };
  }
  const [from, to] = [Date.parse(`${q.get("from")}T00:00:00`), Date.parse(`${q.get("to")}T00:00:00`) + DAY];
  if (from >= to) return "The end date is before the start date.";
  if (from < Date.now() - KEPT * DAY) return `The numbers go back ${KEPT} days.`;
  return { from, to, step: to - from > 3 * DAY ? DAY : HOUR };
}

const partOf = (s: MockSite, name: string) => (name === s.main ? 0.9 : 0.1 / Math.max(1, s.environments.length - 1));

function figures(s: MockSite, request: Request) {
  const q = search(request);
  const time = timeOf(q);
  if (typeof time === "string") return problem(400, time);
  const { from, to, step } = time;
  const now = mode();
  const mine = openEnvironments(s).filter((e) => e.release > 0);
  const asked = q.get("environment") ? mine.filter((e) => e.name === q.get("environment")) : mine;
  const starts = Array.from({ length: Math.round((to - from) / step) }, (_, i) => from + i * step);
  const perStep = (s.requests24h * step) / DAY;
  const at = (start: number, name: string, before = false): TrafficTotals => {
    if (now === "new" && (before || start < to - step)) return none();
    const failing = now === "failing" && name === s.main && start >= to - Math.max(2, starts.length / 8) * step;
    return totals(start > Date.now() ? 0 : Math.round(perStep * partOf(s, name) * busy(start) * (before ? 0.87 : 1)), failing ? 0.38 : 0.002, now === "slow" && !before ? 25 : 1 + ((start / step) % 5) / 20);
  };
  const gone = (i: number) => now === "gap" && i >= 3 && i <= 5;
  const steps = starts.map((start, i): TrafficStep => ({ at: new Date(start).toISOString(), ...(gone(i) ? { ...none(), unmeasured: true } : add(asked.map((e) => at(start, e.name)))) }));
  const environments = Object.fromEntries(mine.map((e) => [e.name, add(starts.filter((_, i) => !gone(i)).map((start) => at(start, e.name)))]));
  const failed = Object.entries(environments).find(([name, t]) => now === "failing" && name === s.main && t.requests > 0);
  return HttpResponse.json({
    range: q.get("range") ?? "", from: new Date(from).toISOString(), to: new Date(to).toISOString(), step_seconds: step / 1000, recording: now !== "off", steps, unmeasured: steps.filter((x) => x.unmeasured).length, environments, kept_days: KEPT,
    total: add(steps),
    ...(now === "new" ? { not_compared: "too_new" } : now === "gap" ? { not_compared: "not_measured" } : { before: add(starts.flatMap((start) => asked.map((e) => at(start, e.name, true)))) }),
    ...(failed && asked.some((e) => e.name === failed[0]) && { failing: { environment: failed[0], since: new Date(to - Math.max(2, Math.round(starts.length / 8)) * step).toISOString(), failed: failed[1].classes["5xx"]! - failed[1].refused, release: asked.find((e) => e.name === failed[0])!.release } }),
  });
}

export const siteTrafficHandlers = [http.get(`${SITES_BASE}/:site/traffic/figures`, forSite("open", figures))];
