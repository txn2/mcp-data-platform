import { http, HttpResponse } from "msw";

import type { ActivitySummary, CallTotals } from "@/api/portal/hooks/activitySummary";
import type { AuditEvent } from "@/api/admin/types";
import { isHeld } from "@/lib/heldCall";
import { MOCK_CALLER_EMAIL } from "../data/audit";
import { mockCallRecords } from "../data/calls";
import { mockEvents } from "../data/events";
import { KEPT_DAYS, mockSessions } from "../data/sessions";
import { mockTitleOf } from "../data/toolStore";

// The reader's own calls in numbers (#3310).

const HOUR = 3_600_000;
const DAY = 24 * HOUR;

const mine = mockEvents().map((e) => e.event).filter((e) => e.user_id === MOCK_CALLER_EMAIL);
const kept = new Set(mockSessions.map((s) => s.id));
const failed = (e: AuditEvent) => !e.success && !isHeld(e);
const between = (from: number, to: number) => mine.filter((e) => { const at = Date.parse(e.timestamp); return at >= from && at < to; });

function totals(events: AuditEvent[]): CallTotals {
  const took = events.map((e) => e.duration_ms).sort((a, b) => a - b);
  const at = (share: number) => took[Math.min(took.length - 1, Math.floor(took.length * share))] ?? null;
  return { calls: events.length, failed: events.filter(failed).length, median_ms: at(0.5), p95_ms: at(0.95) };
}

/** The start of a day, some days later. */
const dayAt = (of: number, later = 0) => { const d = new Date(of); return new Date(d.getFullYear(), d.getMonth(), d.getDate() + later).getTime(); };

/** The time that is asked for and the time before it, as the server cuts them
 * (internal/period): whole days of the reader, today included up to now, are
 * compared with as many days before, up to the same time of day. */
function periodOf(asked: string) {
  const now = Date.now();
  const hours = { "1h": ["5m", HOUR / 12, 12], "24h": ["hour", HOUR, 24] } as const;
  if (asked === "1h" || asked === "24h") {
    const [step, size, count] = hours[asked];
    const from = Math.floor(now / size) * size - (count - 1) * size;
    return { step, from, to: now, before: [from - count * size, now - count * size] as const, starts: Array.from({ length: count }, (_, i) => from + i * size) };
  }
  const own = asked.includes("..") ? asked.split("..") : null;
  const from = own ? dayAt(Date.parse(`${own[0]}T00:00:00`)) : dayAt(now, 1 - (Number.parseInt(asked, 10) || 7));
  const end = dayAt(own?.[1] ? Date.parse(`${own[1]}T00:00:00`) : now, 1);
  const to = Math.min(end, now);
  const days = Math.round((end - from) / DAY);
  const starts: number[] = [];
  for (let at = from; at < to; at = days === 1 ? at + HOUR : dayAt(at, 1)) starts.push(at);
  const until = new Date(to);
  until.setDate(until.getDate() - days);
  return { step: days === 1 ? ("hour" as const) : ("day" as const), from, to, before: [dayAt(from, -days), until.getTime()] as const, starts };
}


function toolsOf(events: AuditEvent[]) {
  const by = new Map<string, { tool: string; title: string; calls: number; failed: number }>();
  for (const e of events) {
    const tool = by.get(e.tool_name) ?? { tool: e.tool_name, title: mockTitleOf(e.tool_name), calls: 0, failed: 0 };
    by.set(e.tool_name, { ...tool, calls: tool.calls + 1, failed: tool.failed + (failed(e) ? 1 : 0) });
  }
  return [...by.values()].sort((a, b) => b.calls - a.calls);
}

export const activityHandlers = [
  http.get("/api/v1/portal/activity/summary", ({ request }) => {
    const { step, from, to, before, starts } = periodOf(new URL(request.url).searchParams.get("f.at") ?? "7d");
    const events = between(from, to);
    const tools = toolsOf(events);
    const slowest = [...events].sort((a, b) => b.duration_ms - a.duration_ms).slice(0, 5);
    const answer: ActivitySummary = {
      from: new Date(from).toISOString(),
      to: new Date(to).toISOString(),
      step,
      parts: starts.map((at, i) => ({ from: new Date(at).toISOString(), to: new Date(starts[i + 1] ?? to).toISOString(), ...totals(between(at, starts[i + 1] ?? to)) })),
      total: totals(events),
      before: before[0] < Date.now() - KEPT_DAYS * DAY ? null : totals(between(...before)),
      tools: tools.slice(0, 8),
      tool_count: tools.length,
      slowest: slowest.map((e) => ({ event_id: e.id, session_id: kept.has(e.session_id) ? e.session_id : undefined, call_id: mockCallRecords.find((c) => c.event_id === e.id)?.id, tool: e.tool_name, title: mockTitleOf(e.tool_name), purpose: e.purpose || undefined, at: e.timestamp, duration_ms: e.duration_ms })),
      retention_days: KEPT_DAYS,
      ever: true,
    };
    return HttpResponse.json(answer);
  }),
];
