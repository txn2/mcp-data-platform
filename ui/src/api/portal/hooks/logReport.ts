import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { readRefusal } from "@/api/authed";
import { ApiError, apiFetch, apiFetchRaw } from "../client";
import { LOGS, queryOf, type LogEntry } from "./logs";
import type { WorkItem } from "./work";

// Reports over logs (#3714): one figure of a log, by one thing down and one
// across, for some days and projects.

export interface Choice {
  key: string;
  label: string;
}

/** What a report is asked. Whatever is left out is the server's choice, and its answer says which. */
export interface ReportAsked {
  log: string;
  /** A field, or "count". */
  show?: string;
  rows?: string;
  columns?: string;
  from?: string;
  to?: string;
  project?: string;
  currency?: string;
  /** Of work items: "open", "closed" or "any". */
  states?: string;
  /** Of work items: the time zone their days are in. An entry has a day of its own. */
  tz?: string;
}

/** Which choice names something that is gone, or that the reader has no access to. The two are not told apart. */
export type Missing = "log" | "show" | "rows" | "columns" | "project";

export interface ReportCell {
  text: string;
  value: number;
  count: number;
}

export interface ReportLine extends Choice {
  /** By the key of the column. One without entries is left out. */
  cells: Record<string, ReportCell>;
  total: ReportCell;
}

/** How much of the days of a report is closed (#3737). */
export interface ReportClosed {
  period: "whole" | "part" | "none";
  /** The last day that is closed in every project of the report. */
  up_to?: string;
}

export interface LogReport {
  log: string;
  show: string;
  rows: Choice;
  columns: Choice | null;
  /** Of an amount: the one that is shown. */
  currency?: string;
  choices: { shows: Choice[]; dimensions: Choice[]; currencies?: string[] };
  columns_found: Choice[];
  lines: ReportLine[];
  all: { cells: Record<string, ReportCell>; total: ReportCell };
  entries: number;
  /** Of a logbook. Work items have no closed days. */
  closed?: ReportClosed;
}

const readReport = (asked: ReportAsked) => apiFetch<LogReport>(`/log-report?${queryOf(asked)}`).then((r) => ({ ...r, currency: r.currency ?? asked.currency ?? r.choices.currencies?.[0] }));

/** Amounts in several currencies are not added together: the refusal names them, and the first is shown. */
const inOneCurrency = (asked: ReportAsked) =>
  readReport(asked).catch((error: { status?: number; body?: { currencies?: string[] } }) => {
    const first = !asked.currency && error.status === 400 && error.body?.currencies?.[0];
    if (first) return readReport({ ...asked, currency: first });
    throw error;
  });

export const useLogReport = (asked: ReportAsked) =>
  useQuery({ queryKey: [...LOGS, "report", asked], queryFn: () => inOneCurrency(asked), placeholderData: keepPreviousData, enabled: asked.log !== "", retry: false });

/** One figure of a report, by the keys of its row and column. Undefined is all of them. */
export interface Behind {
  row?: string;
  column?: string;
}

/** An empty key is a value of its own: the entries without one. */
const behindQuery = ({ row, column }: Behind) => new URLSearchParams([...(row === undefined ? [] : [["row", row]]), ...(column === undefined ? [] : [["column", column]])]).toString();

export const useReportEntries = (asked: ReportAsked, behind: Behind, limit: number) =>
  useQuery({
    queryKey: [...LOGS, "report-entries", asked, behind, limit],
    queryFn: () => apiFetch<{ entries: LogEntry[]; total: number }>(`/log-report/entries?${[queryOf(asked), behindQuery(behind), queryOf({ limit })].filter(Boolean).join("&")}`),
    placeholderData: keepPreviousData,
  });

/** The work items that one figure of a report over work items counts (#3739). */
export const useReportItems = (asked: ReportAsked, behind: Behind, limit: number) =>
  useQuery({
    queryKey: [...LOGS, "report-items", asked, behind, limit],
    queryFn: () => apiFetch<{ items: WorkItem[]; total: number }>(`/log-report/entries?${[queryOf(asked), behindQuery(behind), queryOf({ limit })].filter(Boolean).join("&")}`),
    placeholderData: keepPreviousData,
  });

/** The entries of a report as a file. */
export async function readReportFile(asked: ReportAsked): Promise<Blob> {
  const res = await apiFetchRaw(`/log-report.csv?${queryOf(asked)}`);
  if (res.ok) return res.blob();
  const { detail, body } = await readRefusal(res);
  throw new ApiError(res.status, detail, body);
}
