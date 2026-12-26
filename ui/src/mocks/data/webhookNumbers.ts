import type { WebhookAckLatency, WebhookReplicaSpool, WebhookSourceStatus, WebhookStatus, WebhookStatusOverview, WebhookStatusRange } from "@/api/admin/types";
import { ago, eventsBetween, listedWebhook, MINUTE, mockWebhookStore, refusedLines, type MockSource } from "./webhookStore";

// What came in over a time and how the servers kept up, as
// /admin/webhooks/status answers it. localStorage["mock-servers"] is "stuck"
// where events cannot be saved, "gone" where a server stopped, and "none"
// where events do not wait on a server.

const GB = 1_000_000_000;
const NOTHING: WebhookAckLatency = { count: 0, p50_ms: 0, p99_ms: 0, max_ms: 0, slowest: null };

function answered(s: MockSource, minutes: number): WebhookAckLatency {
  const count = s.answers ? eventsBetween(s, minutes, 0) : 0;
  if (!s.answers || !count) return NOTHING;
  const [p50_ms, p99_ms, max_ms] = s.answers;
  return { count, p50_ms, p99_ms, max_ms, slowest: { at: ago(minutes / 3), total_ms: max_ms, buffer_ms: Math.round(max_ms * 0.2), mark_ms: Math.round(max_ms * 0.1), put_ms: Math.round(max_ms * 0.7) } };
}

function counts(s: MockSource, minutes: number): Record<string, number> {
  const accepted = eventsBetween(s, minutes, 0);
  const out: Record<string, number> = accepted ? { accepted } : {};
  for (const [at, outcome, , count] of s.refused) if (at <= minutes) out[outcome] = (out[outcome] ?? 0) + count;
  return out;
}

const hourStart = (minutes: number) => `${ago(minutes).slice(0, 13)}:00:00Z`;

export function mockWebhookStatusOf(s: MockSource): WebhookStatus {
  const seen = s.last !== null;
  return {
    last_hour: counts(s, 60), last_day: counts(s, 1440),
    last_segment_at: s.last === null ? null : ago(s.last), last_compacted_window: seen ? hourStart((s.last ?? 0) + 60) : null,
    pending: s.unpacked?.count ?? 0, failing: s.unpacked?.count ?? 0, last_error: s.unpacked?.note,
    oldest_window: seen ? hourStart(Math.min(400, s.events ? 260 : 1) * 1440) : null,
    ack_last_hour: answered(s, 60), ack_last_day: answered(s, 1440),
    rejections: refusedLines().filter((r) => r.source === s.source.name).slice(0, 50),
    segments_open_window: s.daily ? 38 : 0, segments_per_window_p95: s.daily ? 120 : 0,
  };
}

const HEALTH = { off: "disabled", failing: "failing", silent: "silent", receiving: "receiving" } as const;

function statusOf(s: MockSource): WebhookSourceStatus {
  const { name, enabled, auth, connection, table, config } = s.source;
  const { rejections: _r, last_segment_at, last_compacted_window: _w, oldest_window: _o, ...status } = mockWebhookStatusOf(s);
  return { name, enabled, health: HEALTH[listedWebhook(s).state], auth_mode: auth.mode, input: config.input ?? "http", connection, table, last_event_at: last_segment_at, ...status };
}

const serverMood = () => globalThis.localStorage?.getItem("mock-servers") ?? "";
const REFUSED = "opening s3://webhook-archive/: connect: connection refused";

function servers(): WebhookReplicaSpool[] {
  const mood = serverMood();
  if (mood === "none") return [];
  return [0, 1].map((i) => {
    const works = { replica: `portal-${i}`, dir: "/var/lib/portal/events", bytes: 12_000 + i * 7000, events: 12 + i * 7, files: 1 + i, oldest_at: ago(0.05 + i * 0.03), max_bytes: GB, max_age_seconds: 3600, drained_events: 5210 + i * 377, drain_failures: 0, last_drain_at: ago(0.05), last_error: "", started_at: ago(9 * 1440), updated_at: ago(0.2), reporting: true };
    if (mood === "stuck") return { ...works, events: 900 + i * 40, bytes: 900_000, oldest_at: ago(22 - i), drain_failures: 18 + i, last_error: REFUSED };
    return mood === "gone" && i === 1 ? { ...works, events: 14, bytes: 14_000, oldest_at: ago(31), updated_at: ago(26), reporting: false } : works;
  });
}

const STEPS: Record<string, [number, number]> = { hour: [60, 1], day: [1440, 15], week: [10_080, 60] };

export interface MockTime { range: WebhookStatusRange; from?: number; to?: number }

/** The moments of a time: how long a step is, and where each starts. */
function momentsOf({ range, from = 0, to = Date.now() }: MockTime) {
  const span = STEPS[range];
  const size = (span?.[1] ?? 60) * MINUTE;
  const start = span ? Date.now() - span[0] * MINUTE : from;
  const first = Math.ceil(start / size) * size;
  const all = Array.from({ length: Math.max(0, Math.ceil((to - first) / size)) }, (_, i) => first + i * size);
  return { size, start, until: to, all };
}

export function mockWebhookOverview(time: MockTime, only: string): WebhookStatusOverview {
  const { size, start, until, all } = momentsOf(time);
  const sources = mockWebhookStore().filter((s) => !only || s.source.name === only);
  const now = Date.now();
  const minutes = (at: number) => Math.max(0, (now - at) / MINUTE);
  const cells = all.flatMap((at) => sources.map((s) => ({ at, s, accepted: eventsBetween(s, minutes(at), minutes(at + size)) }))).filter((c) => c.accepted > 0);
  const lines = refusedLines().filter((r) => (!only || r.source === only) && Date.parse(r.at) >= start && Date.parse(r.at) < until);
  const iso = (at: number) => new Date(at).toISOString();
  const received = all.map((at) => cells.filter((c) => c.at === at).reduce((n, c) => n + c.accepted, 0));
  const spools = servers();
  const waits = spools.reduce((n, s) => n + s.events, 0);
  const hours = all.filter((at) => at % (60 * MINUTE) === 0 && at + 60 * MINUTE < now);
  const big = [...sources].sort((a, b) => b.daily - a.daily)[0];
  return {
    generated_at: iso(now), range: time.range, from: iso(start), until: iso(until), bucket_seconds: size / 1000, silent_after_seconds: 86_400,
    sources: sources.map(statusOf),
    volume: [...cells.map((c) => ({ at: iso(c.at), source: c.s.source.name, outcome: "accepted", count: c.accepted })), ...lines.map((r) => ({ at: iso(Math.floor(Date.parse(r.at) / size) * size), source: r.source, outcome: r.outcome, count: r.count }))],
    rejections: lines.slice(0, 50),
    spools,
    history: {
      statuses: [],
      replicas: all.flatMap((at, i) => spools.map((s, n) => ({ at: iso(at), replica: s.replica, received_events: Math.round((received[i] ?? 0) / 2), drained_events: Math.max(0, Math.round((received[i] ?? 0) / 2) - (i === all.length - 1 ? s.events : 0)), drained_bytes: 0, spool_bytes: 0, spool_events: i === all.length - 1 ? s.events : 3 + ((i * 3 + n) % 9), oldest_age_seconds: 2 }))),
      waiting: spools.length ? { events: Math.max(waits, 34), at: iso(all[Math.floor(all.length / 2)] ?? now) } : null,
      ack: cells.filter((c) => c.s.answers).map((c) => ({ at: iso(c.at), source: c.s.source.name, count: c.accepted, p50_ms: c.s.answers![0], p99_ms: Math.round(c.s.answers![1] * (0.7 + ((c.at / size) % 5) / 10)), max_ms: c.s.answers![2], buffer_ms: 10, mark_ms: 8, put_ms: 18 })),
      ack_edges_ms: [10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10_000, 30_000],
      compactions: hours.flatMap((at) => (big?.daily ? [{ source: big.source.name, window_start: iso(at), at: iso(at + 62 * MINUTE), duration_ms: 1800, lag_seconds: 130 + ((at / size) % 9) * 8, segments: 12, events: 900, input_bytes: 90_000, decoded_bytes: 400_000, output_bytes: 60_000 }] : [])),
      storage: sources.filter((s) => s.bytes > 0).map((s) => ({ source: s.source.name, raw_bytes: Math.round(s.bytes * 0.02), raw_segments: 40, compacted_bytes: Math.round(s.bytes * 0.98), compacted_windows: 800, events: s.events })),
      sizing: { memory_limit_bytes: 2 * GB, largest: big?.daily ? { source: big.source.name, window_start: iso(now - 90 * MINUTE), decoded_bytes: 310_000_000, input_bytes: 40_000_000, events: 48_000, percent_of_limit: 15.5 } : null, warn_at_percent: 50, warning: false },
    },
  };
}
