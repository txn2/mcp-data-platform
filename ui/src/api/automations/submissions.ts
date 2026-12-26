import { useQuery } from "@tanstack/react-query";

import { useServerList, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { ApiError, apiFetch, apiFetchRaw } from "../portal/client";
import { one, pathOf, post } from "./keys";

// What people sent with the form of an automation (#3415). Every answer was
// written by a stranger: it is shown as text, whatever it says.

export interface Question {
  name: string;
  label?: string;
  /** text, long_text, email, number, date, single_choice, multiple_choice, checkbox, hidden or file. */
  type?: string;
  encrypted?: boolean;
  /** Whether the form still asks it, and in which versions it did. */
  now: boolean;
  from_version?: number;
  to_version?: number;
}

export interface FormFacts {
  questions: Question[];
  /** 0 keeps them for good. */
  kept_days: number;
  table?: string;
  connection?: string;
  total: number;
}

export interface Submission {
  id: string;
  received_at: string;
  version?: number;
  by?: string;
  /** What was asked at the time. */
  asked: string[];
  answers: Record<string, unknown>;
  /** Answers that are there and not shown. */
  encrypted?: string[];
}

export interface OneSubmission {
  item: Submission;
  /** Where it stands in the list it was opened from. 0: that list does not have it. */
  place: { previous?: string; next?: string; position: number; total: number };
}

export interface ShownAnswers {
  answers: Record<string, unknown>;
  unreadable?: Record<string, "key_missing" | "earlier_release">;
}

const keyOf = (id: string) => [...one(id), "submissions"];
const at = (id: string, rest: string) => pathOf(id, `/submissions/${rest}`);

/** Missing for an automation that never had a form. */
export const useFormFacts = (id: string) => useQuery({ queryKey: [...keyOf(id), "form"], queryFn: () => apiFetch<FormFacts>(at(id, "form")), retry: false });

export const useSubmissions = (id: string, state: ListState, enabled = true) =>
  useServerList<Submission, { encrypted?: boolean }>({ queryKey: keyOf(id), path: at(id, "list"), state, people: ["by"], enabled });

/** The newest one, and how many there are. */
export const useNewestSubmission = (id: string, enabled: boolean) =>
  useQuery({ queryKey: [...keyOf(id), "newest"], queryFn: () => apiFetch<ServerList<Submission>>(at(id, "list?per_page=1")), enabled, retry: false });

export const useSubmission = (id: string, submission: string | undefined, search: string) =>
  useQuery({
    queryKey: [...keyOf(id), "one", submission, search],
    queryFn: () => apiFetch<OneSubmission>(at(id, `one/${encodeURIComponent(submission!)}${search && `?${search}`}`)),
    enabled: submission !== undefined,
    retry: false,
  });

/** Reads encrypted answers. Each reading is written down in the audit log. */
export const showAnswers = (id: string, submission: string, names?: string[]) => post<ShownAnswers>(at(id, `one/${encodeURIComponent(submission)}/show`), names ? { names } : {});

const FILE_NAME = /filename="?([^";]+)"?/i;

/** The submissions as a spreadsheet: those the list has when `search` says what it is narrowed to. */
export async function readExport(id: string, format: "xlsx" | "csv", search: string, encrypted: boolean): Promise<{ blob: Blob; name?: string }> {
  const query = new URLSearchParams(search);
  query.set("format", format);
  if (encrypted) query.set("encrypted", "include");
  const res = await apiFetchRaw(at(id, `file?${query}`));
  if (!res.ok) {
    const said = (await res.json().catch(() => ({}))) as { detail?: string };
    throw new ApiError(res.status, said.detail ?? "The file could not be made", said);
  }
  return { blob: await res.blob(), name: FILE_NAME.exec(res.headers.get("Content-Disposition") ?? "")?.[1] };
}
