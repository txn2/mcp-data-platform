import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { apiFetch } from "../client";
import type { AttributeDefinition, AttributeType, Money } from "./attributes";
import { projectPath, PROJECTS } from "./projectHeader";
import { WORK } from "./work";

// Logs: entries recorded on projects, epics and work items (#3712), what they
// add up to beside a budget (#3713). The server decides what each reader is
// shown: a field, a figure or an entry they may not read is absent from every
// answer here. Without any log the list is empty, and nothing of this is drawn.

export const LOG_TARGETS = ["project", "epic", "work_item"] as const;
export type LogTarget = (typeof LOG_TARGETS)[number];

/** A figure as it is shown, and as a number: minutes of a duration, whole units of an amount. */
export interface Amount {
  field: string;
  label: string;
  type: AttributeType;
  text: string;
  value: number;
  currency?: string;
}

/** The field of a log that is compared with an attribute, named "group.key". */
export interface LogBudget {
  field: string;
  attribute: string;
  label: string;
  /** The percentages of it at which people are told (#3738). */
  tell?: number[];
}

export interface Log {
  key: string;
  label: string;
  description: string;
  on: LogTarget[];
  every_project: boolean;
  /** Where it is not on every project: the ones the reader opens where it is on. */
  projects?: string[];
  /** Who records for another person. */
  others: "leads" | "members";
  fields: AttributeDefinition[];
  budget: LogBudget | null;
  position: number;
  /** Sent to administrators only. */
  entries?: number;
}

export interface EntryPerson {
  email: string;
  name: string;
}

export type EntryValueOf = string | number | boolean | Money;

export interface EntryValue {
  field: string;
  label: string;
  type: AttributeType;
  /** Null is a connection the reader does not see: it is set, and has no name. */
  value: EntryValueOf | null;
  text: string;
}

/** Up to which day a logbook is closed on a project, that day included (#3737). */
export interface ClosedDays {
  /** YYYY-MM-DD */
  up_to: string;
  by: EntryPerson;
  at: string;
}

/** What a close would cover. */
export interface Closing {
  entries: number;
  totals: Amount[];
  /** There are entries in sub-projects that the reader does not open. */
  more: boolean;
}

/** What an entry is recorded on. */
export interface EntryOn {
  kind: LogTarget;
  id: string;
  reference?: string;
  title: string;
  project: { id: string; name: string };
  url: string;
}

export interface LogEntry {
  id: string;
  log: string;
  log_label: string;
  on: EntryOn;
  person: EntryPerson;
  /** YYYY-MM-DD */
  day: string;
  note: string;
  values: EntryValue[];
  by: EntryPerson;
  by_agent: boolean;
  version: number;
  created_at: string;
  updated_at: string;
  can_change: boolean;
  archived?: boolean;
  /** Its day is closed. */
  closed?: boolean;
}

export interface Budget {
  attribute: string;
  label: string;
  of: LogTarget;
  budget: Amount;
  used: Amount;
  left?: Amount;
  over?: Amount;
  percent: number;
  /** On an epic: what the budgets of its work items add up to. */
  given_out?: Amount;
}

/** What one log holds: how many entries, and what its fields add up to. */
export interface Logged {
  log: string;
  label: string;
  count: number;
  totals: Amount[];
  budget?: Budget;
}

export interface LoggedOn {
  logs: Logged[];
  /** The logs the reader records in here, by key. */
  recordable: string[];
  /** The ones of those where they record for others. */
  for_others: string[];
  /** The fields the reader fills in here, by log. */
  fields?: Record<string, string[]>;
  /** The budget of the epic, on a work item without one of its own. */
  above?: Budget;
  /** The logbooks that are closed here up to a day. */
  closed?: Record<string, ClosedDays>;
  archived: boolean;
}

export interface ProjectLog {
  log: string;
  label: string;
  description: string;
  on: LogTarget[];
  every_project: boolean;
  is_on: boolean;
  closed?: ClosedDays;
}

export interface NewEntry {
  log: string;
  kind: LogTarget;
  id: string;
  person?: string;
  day?: string;
  note?: string;
  values: Record<string, EntryValueOf>;
}

/** A field with an empty value is cleared; one left out is kept. */
export interface EntryPatch extends Partial<Omit<NewEntry, "log" | "values">> {
  values?: Record<string, EntryValueOf | null>;
  base_version: number;
}

export interface EntriesAsked {
  kind?: LogTarget;
  id?: string;
  /** Also what is recorded on the parts of it. */
  under?: boolean;
  log?: string;
  from?: string;
  to?: string;
  offset?: number;
  limit?: number;
}

export interface EntriesFound {
  entries: LogEntry[];
  total: number;
  totals: Logged[];
}

export interface EntryDay {
  day: string;
  totals: Amount[];
  entries: LogEntry[];
}

export interface MyEntries {
  days: EntryDay[];
  totals: Logged[];
}

/** A value by its label, as the history of an entry shows it. */
export interface SaidValue {
  label: string;
  text: string;
}

export interface EntryChange {
  at: string;
  by: EntryPerson;
  by_agent: boolean;
  was: SaidValue[];
  now: SaidValue[];
}

/** The key of everything about logs. */
export const LOGS = ["logs"] as const;
const ENTRIES = "/log-entries";
const entryAt = (id: string) => `${ENTRIES}/${encodeURIComponent(id)}`;

/** The parameters that are set. */
export function queryOf(asked: object): string {
  const set = Object.entries(asked).filter(([, v]) => v !== undefined && v !== "" && v !== false);
  return new URLSearchParams(set.map(([k, v]) => [k, String(v)])).toString();
}

/** The logs in use in any project the reader opens. Empty where there are none, and while that is not known. */
export function useLogs(): Log[] {
  return useLogsRead().data ?? NONE;
}
const NONE: Log[] = [];

export const useLogsRead = () => useQuery({ queryKey: [...LOGS, "all"], queryFn: () => apiFetch<{ logs: Log[] }>("/logs"), select: (r) => r.logs, staleTime: 60_000, retry: false });

const projectLogsKey = (project: string) => [...LOGS, "project", project] as const;

/** The logs a project can use, and which are on. */
export const useProjectLogs = (project: string, enabled = true) =>
  useQuery({ queryKey: projectLogsKey(project), queryFn: () => apiFetch<{ logs: ProjectLog[] }>(`${projectPath(project)}/logs`), select: (r) => r.logs, enabled });

export function useTurnLog(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ log, on }: { log: string; on: boolean }) => apiFetch<unknown>(`${projectPath(project)}/logs/${encodeURIComponent(log)}`, { method: "PUT", body: JSON.stringify({ on }) }),
    onSettled: () => rereadLogs(qc),
  });
}

const closedAt = (project: string, log: string) => `${projectPath(project)}/logs/${encodeURIComponent(log)}/closed`;

export const useClosing = (project: string, log: string, upTo: string) =>
  useQuery({ queryKey: [...LOGS, "closing", project, log, upTo], queryFn: () => apiFetch<Closing>(`${closedAt(project, log)}?${queryOf({ up_to: upTo })}`), enabled: upTo !== "", placeholderData: keepPreviousData });

/** Closes a logbook up to a day, or opens it again where there is none. */
export function useCloseLog(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ log, up_to, expected }: { log: string; up_to?: string; /** The entries the dialog named: one that was added since is refused. */ expected?: number }) =>
      apiFetch<{ logs: ProjectLog[] }>(closedAt(project, log), up_to ? { method: "PUT", body: JSON.stringify({ up_to, expected }) } : { method: "DELETE" }),
    onSettled: () => rereadLogs(qc),
  });
}

/** What is recorded on one project, epic or work item. */
export const readLogged = (kind: LogTarget, id: string) => ({ queryKey: [...LOGS, "logged", kind, id], queryFn: () => apiFetch<LoggedOn>(`/logged?${queryOf({ kind, id })}`) });
export const useLogged = (kind: LogTarget, id: string, enabled = true) => useQuery({ ...readLogged(kind, id), enabled: enabled && id !== "" });

export const useLogEntries = (asked: EntriesAsked, enabled = true) =>
  useQuery({ queryKey: [...LOGS, "entries", asked], queryFn: () => apiFetch<EntriesFound>(`${ENTRIES}?${queryOf(asked)}`), placeholderData: keepPreviousData, enabled });

export const useMyEntries = (from: string, to: string) =>
  useQuery({ queryKey: [...LOGS, "mine", from, to], queryFn: () => apiFetch<MyEntries>(`/my-entries?${queryOf({ from, to })}`), placeholderData: keepPreviousData });

export const readEntryHistory = (id: string) => apiFetch<{ changes: EntryChange[] }>(`${entryAt(id)}/history`);

/** Reads again what shows entries: the figures, the lists of work and the histories. */
export function rereadLogs(qc: QueryClient) {
  return Promise.all([LOGS, WORK, PROJECTS].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

/** Recording, changing and deleting entries. */
export function useEntryChanges() {
  const qc = useQueryClient();
  const reread = () => void rereadLogs(qc);
  const add = useMutation({
    mutationFn: ({ entry, again }: { entry: NewEntry; again?: boolean }) => apiFetch<{ entries: LogEntry[]; existing: LogEntry[] }>(ENTRIES, { method: "POST", body: JSON.stringify({ entries: [entry], ...(again && { again }) }) }),
    onSuccess: reread,
  });
  const change = useMutation({ mutationFn: ({ id, patch }: { id: string; patch: EntryPatch }) => apiFetch<LogEntry>(entryAt(id), { method: "PATCH", body: JSON.stringify(patch) }), onSettled: reread });
  const remove = useMutation({ mutationFn: (id: string) => apiFetch<{ undo?: UndoTicket }>(entryAt(id), { method: "DELETE" }), onSettled: reread });
  return { add, change, remove, reread };
}
