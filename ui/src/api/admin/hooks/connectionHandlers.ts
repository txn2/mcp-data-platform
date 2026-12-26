import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { AUTOMATIONS } from "@/api/automations/keys";
import type { CallCondition, CallHandlerDetail, CallHandlerKind, HandlerFailure, ScriptParam } from "@/api/portal/hooks/callHandlers";
import { apiFetch as portalFetch } from "@/api/portal/client";
import { basedOn } from "@/api/changes";
import { apiFetch } from "../client";
import { CONNECTIONS } from "./connectionList";

// The handlers of a connection (#3463) and trying a call on them (#3464).

export type { CallCondition, CallHandlerKind, HandlerFailure, ScriptParam };

export interface ConnectionHandler extends CallHandlerDetail {
  automation: { id: string; name: string; display_name?: string; description?: string; owner_email?: string; version: number };
  created_at?: string;
  updated_by?: string;
  updated_at?: string;
  /** Why the version it runs cannot do this. Empty when it can. */
  cannot_run?: string;
}

interface HandlerList {
  /** The name its calls carry, which a handler has to name. */
  connection: string;
  data: ConnectionHandler[];
}

const keyOf = (connection: string) => [...CONNECTIONS, "handlers", connection] as const;
const pathOf = (connection: string) => `/connections/${encodeURIComponent(connection)}/handlers`;

export const useConnectionHandlers = (connection: string) =>
  useQuery({ queryKey: keyOf(connection), queryFn: () => portalFetch<HandlerList>(pathOf(connection)) });

/** The pages of the automations show the same handlers. */
function useHandlersChanged() {
  const qc = useQueryClient();
  return () => Promise.all([[...CONNECTIONS, "handlers"], AUTOMATIONS].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

export interface HandlerInput {
  kind: CallHandlerKind;
  connection: string;
  operations: string[];
  personas: string[];
  users: string[];
  everyone: boolean;
  conditions: CallCondition[];
  args: Record<string, unknown>;
  timeout_ms?: number;
  on_failure?: string;
  items_path?: string;
  plan?: boolean;
  plan_margin?: number;
  protected?: string[];
  approve?: boolean;
  /** The version that was on the screen, for `approve`. A newer one is refused. */
  version?: number;
}

const post = (path: string, body?: object) => portalFetch<ConnectionHandler>(path, { method: "POST", body: body && JSON.stringify(body) });

export const addHandler = (automation: string, input: HandlerInput) => post(`/scripts/${encodeURIComponent(automation)}/handlers`, input);
/** With `version`, it is refused when somebody else changed the handler since. */
export const changeHandler = (id: string, input: Partial<HandlerInput>, version?: string) => portalFetch<ConnectionHandler>(`/handlers/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(input), headers: basedOn(version) });
export const readHandler = async (connection: string, id: string) => (await portalFetch<HandlerList>(pathOf(connection))).data.find((h) => h.handler === id);
export const switchHandler = (id: string, on: boolean) => post(`/handlers/${encodeURIComponent(id)}/${on ? "enable" : "disable"}`);
export const deleteHandler = (id: string) => portalFetch<unknown>(`/handlers/${encodeURIComponent(id)}`, { method: "DELETE" });
export const orderHandlers = (connection: string, ids: string[]) => portalFetch<HandlerList>(`${pathOf(connection)}/order`, { method: "PUT", body: JSON.stringify({ ids }) });

/** One change to the handlers. They are read again after it, also when it failed. */
export function useHandlerChange() {
  const changed = useHandlersChanged();
  return useMutation({ mutationFn: (change: () => Promise<unknown>) => change(), onSettled: () => void changed() });
}

export const useHandlersAgain = useHandlersChanged;

/** What each kind has besides its calls. */
const OWN: Record<CallHandlerKind, (h: ConnectionHandler) => Partial<HandlerInput>> = {
  policy: (h) => ({ on_failure: h.on_failure, items_path: h.items_path, plan: h.plan === true, plan_margin: Number(h.plan_margin ?? 0) }),
  transform: (h) => ({ on_failure: h.on_failure, protected: listOf(h.protected) }),
  watch: () => ({}),
};

const listOf = (names?: string[] | null) => names ?? [];

/** The handler as it was, to send again. */
export function inputOf(h: ConnectionHandler): HandlerInput {
  const [personas, users] = [listOf(h.personas), listOf(h.users)];
  return {
    kind: h.kind, connection: h.connection, operations: listOf(h.operations), personas, users, everyone: personas.length + users.length === 0,
    conditions: h.conditions, args: h.args ?? {}, timeout_ms: h.timeout_ms, ...OWN[h.kind](h),
  };
}

export const useHandlerFailures = (id: string, enabled: boolean) =>
  useQuery({ queryKey: [...CONNECTIONS, "handlers", "failures", id], queryFn: () => portalFetch<{ data: HandlerFailure[] }>(`/handlers/${encodeURIComponent(id)}/failures`).then((r) => r.data), enabled });

export interface AutomationChoice {
  id: string;
  name: string;
  display_name?: string;
  description?: string;
  owner_email: string;
  projects?: string[];
  version: number;
  running_version: number;
  /** The version that is approved is written for this too. */
  running_defines: boolean;
  parameters?: ScriptParam[];
  /** It is used as this kind of handler as often as it can be. */
  full?: boolean;
}

interface AutomationChoices {
  /** The function that the code needs. */
  entry: string;
  scripts: AutomationChoice[];
  /** They fit the words, and their code is not written for this. */
  others?: AutomationChoice[];
  more?: boolean;
}

export const useAutomationChoices = (kind: CallHandlerKind, q: string) =>
  useQuery({ queryKey: [...CONNECTIONS, "handler-scripts", kind, q], queryFn: () => portalFetch<AutomationChoices>(`/handler-scripts?${new URLSearchParams({ kind, q })}`) });

export interface CallChoice {
  operations: string[];
  personas: string[];
  users: string[];
  conditions: CallCondition[];
}

export interface CallsThatFit {
  fits: number;
  people: number;
  /** Calls that may fit: what they sent was not kept. */
  not_known: number;
  operations: { operation: string; calls: number }[];
  days: number;
  calls_read: number;
  /** False: there were more calls than were read. */
  all_read: boolean;
  since: string;
}

type Named = { kind: string; name: string };
const callsOf = ({ kind, name }: Named) => `/connections/${encodeURIComponent(kind)}/${encodeURIComponent(name)}/calls`;

/** How many calls of the last 7 days a choice fits. */
export const useCallsThatFit = (connection: Named, choice: CallChoice | null) =>
  useQuery({
    queryKey: [...CONNECTIONS, "fit", connection.kind, connection.name, choice],
    queryFn: () => apiFetch<CallsThatFit>(`${callsOf(connection)}/fit?days=7`, { method: "POST", body: JSON.stringify(choice) }),
    enabled: choice !== null,
    placeholderData: (before) => before,
  });

export interface RecentCall {
  id: string;
  at: string;
  person: string;
  persona?: string;
  tool: string;
  operation: string;
  /** The start of what was sent. */
  line?: string;
  result: "worked" | "failed" | "refused" | "waited";
  by?: string;
  values_kept: boolean;
}

export const useRecentCalls = (connection: Named, q: string, enabled = true) =>
  useQuery({
    queryKey: [...CONNECTIONS, "recent", connection.kind, connection.name, q],
    queryFn: () => apiFetch<{ items: RecentCall[]; total: number; all: number }>(`${callsOf(connection)}/recent?${new URLSearchParams({ days: "7", per_page: "50", ...(q && { q }) })}`),
    enabled,
    placeholderData: (before) => before,
  });

/** What a call sent. Nothing, when that was not kept. */
export const readCall = async (id: string) => (await apiFetch<{ event?: { parameters?: Record<string, unknown> } }>(`/audit/events/${encodeURIComponent(id)}/page`)).event?.parameters;

export interface TestCall {
  tool: string;
  arguments?: Record<string, unknown>;
  as_user?: string;
  as_persona?: string;
  at?: string;
  result?: unknown;
}

export interface TestStep {
  id: string;
  kind: CallHandlerKind;
  script: string;
  outcome: "allow" | "deny" | "require_approval" | "error" | "transformed" | "original";
  ms: number;
  says?: string;
  error?: string;
}

export interface NotApplying {
  id: string;
  kind: CallHandlerKind;
  script: string;
  operations?: string[] | null;
  why?: "off" | "person" | "operation" | "condition";
  condition?: CallCondition;
  personas?: string[] | null;
  users?: string[] | null;
}

export interface TestOutcome {
  outcome: "runs" | "denied" | "held";
  operation?: string;
  persona?: string;
  person_known?: boolean;
  handlers: TestStep[] | null;
  not_applying: NotApplying[] | null;
  reason?: string;
  denied_by?: string;
  protected_column?: boolean;
  approvers?: string[] | null;
  message?: string;
  transforms?: number;
  watches?: number;
  watched_by?: { id: string; script: string }[] | null;
  result?: unknown;
  transform_error?: string;
}

export const useTestCall = (connection: string) =>
  useMutation({ mutationFn: (call: TestCall) => portalFetch<TestOutcome>(`${pathOf(connection)}/test`, { method: "POST", body: JSON.stringify(call) }) });
