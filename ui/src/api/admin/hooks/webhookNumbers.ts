import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { dayAfter, type TimeRange } from "@/lib/chartTime";
import { apiFetch } from "../client";
import type { WebhookStatusOverview } from "../types";
import { WEBHOOKS } from "./webhookList";

// What came in over a time, by source and outcome, and how the servers kept up (#3490).

/** How many days back the numbers go. */
export const KEPT_DAYS = 14;
const HOUR = 3_600_000;
const LOOKS_AGAIN = 30_000;

const NAMED = { "1h": ["hour", HOUR], "24h": ["day", 24 * HOUR], "7d": ["week", 168 * HOUR] } as const;
type Named = keyof typeof NAMED;
const isNamed = (key: string): key is Named => Object.keys(NAMED).includes(key);

/** The start of a day where the reader is. */
const midnight = (day: string) => new Date(`${day}T00:00:00`).getTime();

function ask(source: string, range: Record<string, string>) {
  const q = new URLSearchParams(range);
  if (source) q.set("source", source);
  return apiFetch<WebhookStatusOverview>(`/webhooks/status?${q}`);
}

const between = (from: number, to: number) => ({ range: "custom", from: new Date(from).toISOString(), to: new Date(to).toISOString() });

function timeOf(range: TimeRange): Record<string, string> {
  if (range.key !== "own") return { range: NAMED[isNamed(range.key) ? range.key : "24h"][0] };
  return between(midnight(range.from), Math.min(Date.now(), midnight(dayAfter(range.to, 1))));
}

/** The same time before this one, or null where the numbers no longer go back that far. */
function timeBefore(range: TimeRange): Record<string, string> | null {
  const now = Date.now();
  const [from, to] = range.key === "own" ? [midnight(range.from), midnight(dayAfter(range.to, 1))] : [now - NAMED[isNamed(range.key) ? range.key : "24h"][1], now];
  const start = 2 * from - to;
  return start < now - KEPT_DAYS * 24 * HOUR ? null : between(start, from);
}

const keyOf = (range: TimeRange) => (range.key === "own" ? `${range.from}..${range.to}` : range.key);

/** The numbers of every source, or of one. */
export const useWebhookNumbers = (range: TimeRange, source = "") =>
  useQuery({
    queryKey: [...WEBHOOKS, "numbers", keyOf(range), source],
    queryFn: () => ask(source, timeOf(range)),
    refetchInterval: LOOKS_AGAIN,
    placeholderData: keepPreviousData,
  });

/** What came in during the same time before, to compare with. null: it is no longer kept. */
export const useWebhookNumbersBefore = (range: TimeRange, source = "") =>
  useQuery({
    queryKey: [...WEBHOOKS, "numbers-before", keyOf(range), source],
    queryFn: async () => {
      const time = timeBefore(range);
      return time ? (await ask(source, time)).volume : null;
    },
    staleTime: 5 * 60_000,
  });
