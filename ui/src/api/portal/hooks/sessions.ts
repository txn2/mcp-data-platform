import { useQuery } from "@tanstack/react-query";

import { useServerList, useSteps } from "@/api/list";
import { apiFetch as adminFetch } from "@/api/admin/client";
import type { AuditEvent } from "@/api/admin/types";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch } from "../client";

// Sessions (#3311, #3312): the reader's own, and everyone's for an
// administrator. Both are read the same way; the server says whose they are.

export type SessionKind = "agent" | "portal" | "script" | "transport";

export interface SessionRow {
  id: string;
  /** What it was about, in the words that `title_from` names. */
  title: string;
  title_from: "purpose" | "script" | "tried" | "tool";
  kind: SessionKind;
  /** An address, or an API key. */
  person: string;
  persona?: string;
  started_at: string;
  last_active_at: string;
  calls: number;
  failed: number;
  assets: number;
  insights: number;
  running: boolean;
}

export interface SessionPage extends SessionRow {
  tools: string[];
  connections: string[];
  saved_assets: { id: string; name: string; content_type: string; version: number; created_at: string; deleted_at?: string }[];
  saved_insights: { id: string; category: string; text: string; status: string; created_at: string }[];
  retention_days: number;
  script?: { id: string; name: string; version: number; status: string };
}

export interface SessionStep {
  event_id: string;
  /** Opens the page of the call, for a query or a request. */
  call_id?: string;
  at: string;
  tool: string;
  /** The name of the tool: its own when the platform no longer has it. */
  tool_title: string;
  purpose?: string;
  connection?: string;
  failed: boolean;
  /** It ran nothing: it waits for a person, or was only planned. */
  held: boolean;
  error?: string;
  duration_ms: number;
  /** Where in the automation's code it is written. */
  line?: number;
}

const LOOKS_AGAIN = 5_000;
const keyOf = (all: boolean) => ["activity", all ? "everyone" : "own", "sessions"] as const;
const pathOf = (id: string) => `/sessions/${encodeURIComponent(id)}`;
const fetchFor = (all: boolean) => (all ? adminFetch : apiFetch);

export const useSessionList = (all: boolean, state: ListState) =>
  useServerList<SessionRow, { retention_days: number; filling: boolean }>({ queryKey: keyOf(all), path: "/sessions/list", admin: all, state, people: ["person"], grows: true });

/** One session. While it runs it is read again by itself. */
export const useSession = (all: boolean, id: string) =>
  useQuery({
    queryKey: [...keyOf(all), "one", id],
    queryFn: () => fetchFor(all)<SessionPage>(`${pathOf(id)}/page`),
    refetchInterval: (q) => (q.state.data?.running ? LOOKS_AGAIN : false),
  });

type StepRow = SessionStep & { id: string };
const STEPS = { in: "items", id: (s: StepRow) => s.event_id };

interface StepsAsked {
  all: boolean;
  id: string;
  state: ListState;
  open: OpenRow;
  running: boolean;
}

/** Which way the page beside is, when the open step is the first or the last of its page. */
function overTheEdge(at: number, rows: StepRow[], page: number, last: number): -1 | 0 | 1 {
  if (at === 0 && page > 1) return -1;
  return at >= 0 && at === rows.length - 1 && page < last ? 1 : 0;
}

/** The steps of a session, and the way from the open one to its neighbors, also over the edge of a page. */
export function useSessionSteps({ all, id, state, open, running }: StepsAsked) {
  const from = { queryKey: [...keyOf(all), "one", id, "steps"], path: `${pathOf(id)}/steps`, rows: STEPS, admin: all };
  const list = useServerList<StepRow>({ ...from, state, refetchInterval: running && LOOKS_AGAIN });
  const { rows, total, perPage = 50 } = list;
  const at = rows.findIndex((r) => r.id === open.id);
  const over = overTheEdge(at, rows, state.page, Math.ceil(total / perPage));
  const beside = useServerList<StepRow>({ ...from, state: { ...state, page: state.page + over }, enabled: over !== 0 }).rows;
  const before = over < 0 ? beside : [];
  const after = over > 0 ? beside : [];
  const line = [...before, ...rows, ...after];
  const here = before.length + at;
  const beyond = at < 0 ? undefined : { previous: line[here - 1]?.id, next: line[here + 1]?.id, position: (state.page - 1) * perPage + at + 1, total };
  return { list, steps: useSteps({ open, state, list: { ...list, rows: [] } }, beyond) };
}

/** Everything recorded about one step. */
export const useStep = (all: boolean, id: string | null) =>
  useQuery({
    queryKey: [...keyOf(all), "step", id],
    queryFn: () => fetchFor(all)<AuditEvent>(`${all ? "/audit/events" : "/events"}/${encodeURIComponent(id!)}`),
    enabled: id !== null,
  });
