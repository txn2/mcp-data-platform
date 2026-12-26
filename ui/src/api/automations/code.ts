import { useQuery } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch } from "../portal/client";
import { one, pathOf, post, put } from "./keys";

// The code of an automation: checking it, trying it, saving it, its tests (#3406).

export type Why = "no_code" | "too_long" | "mistakes" | "no_tests" | "tests_failed" | "too_little_tested" | "result_not_tested" | "other";

/** Why code is not saved, in sentences for people. */
export interface Refusal {
  why: Why;
  title: string;
  text?: string;
  items?: { line?: number; to_line?: number; text?: string; hint?: string; name?: string }[];
}

/** What new code does differently with the data of an earlier run. */
export interface Difference {
  run?: string;
  kind: string;
  subject: string;
  detail: string;
}

export interface FunctionWork {
  function: string;
  file?: string;
  line?: number;
  calls: number;
  steps: number;
}

export interface Checked {
  ok: boolean;
  refusals?: Refusal[];
  differences?: Difference[];
  connections?: string[];
  destinations?: string[];
  tools?: string[];
  refresh_targets?: string[];
  libraries?: { name: string; version: number }[];
  library?: boolean;
  dynamic_connections?: boolean;
  dynamic_destinations?: boolean;
  dynamic_tools?: boolean;
  tests?: { passed: number; failed: number; coverage?: { percent: number } };
}

export interface TriedOutput {
  name: string;
  format?: string;
  destination?: string;
  bytes?: number;
  row_count?: number;
  /** A text that was written as it is, so its rows mean nothing. */
  document?: boolean;
  written?: boolean;
  /** Only the data of an asset would be replaced. */
  refresh?: boolean;
  reference?: string;
  table?: string;
}

/** What a try did. Nothing of it is kept, but for the answers that a test can use. */
export interface Tried {
  status: string;
  error?: string;
  /** The environment of an application that it ran in. */
  environment?: string;
  log?: string;
  log_truncated?: boolean;
  metrics?: { duration_ms?: number; queries?: number; exports?: number; steps?: number };
  outputs?: TriedOutput[];
  recording?: string;
  /** Where it stopped before it would write. */
  refused_write?: { call: string; tool?: string };
  state?: Record<string, unknown>;
  steps_by_function?: FunctionWork[];
  writes?: { call: string; count: number; tool?: string }[];
  writes_total?: number;
}

export interface TriedForm {
  accepted: boolean;
  confirmation?: string;
  redirect?: string;
  errors?: Record<string, string>;
  run?: Tried;
}

export interface FormField {
  name: string;
  label?: string;
  help?: string;
  type: string;
  required?: boolean;
  sensitive?: boolean;
  choices?: { value: string; label?: string }[];
  min?: number;
  max?: number;
  max_length?: number;
}

/** What a form asks, with the values of the last submission. */
export interface FormQuestions {
  fields?: FormField[];
  values?: Record<string, unknown>;
  /** The fields whose answers are encrypted: nobody can fill them in for a try but the reader. */
  enter?: string[];
  refusal?: string;
}

/** What a save did for the handlers of calls, which run only approved code. */
export interface HandlerApproval {
  approved: boolean;
  version: number;
  /** What they run now, 0 for none. */
  running_version?: number;
  /** The request that waits for an administrator. */
  request?: string;
  /** Code in it that somebody else saved and nobody approved. */
  unapproved?: { version: number; by: string }[] | null;
}

export interface SavedCode {
  applied: boolean;
  version: number;
  message?: string;
  handler_approval?: HandlerApproval;
  /** Functions that already exist in a library or in another automation. */
  shared_code?: { function: string; library?: string; version?: number; library_function?: string; load?: string; scripts?: string[]; next?: string }[];
  shared_code_count?: number;
}

export interface TestResults {
  version: number;
  saved_at?: string;
  /** false: the version was saved before results were kept. */
  kept: boolean;
  tests?: { name: string; text?: string; passed: boolean; not_run?: boolean; failure?: string; line?: number }[];
  passed: number;
  failed: number;
  percent: number;
  needed: number;
  untested?: { from: number; to: number; code?: string }[];
  untested_lines?: number;
  unread?: string[];
  not_run?: string;
}

export const checkCode = (id: string, source: string) => post<Checked>(pathOf(id, "/validate"), { source });
export const tryCode = (id: string, sent: { source: string; params: Record<string, unknown>; allow_writes: boolean }) => post<Tried>(pathOf(id, "/dry-run"), sent);
export const tryForm = (id: string, sent: { source: string; values: Record<string, unknown>; allow_writes: boolean }) => post<TriedForm>(pathOf(id, "/form-try"), sent);
/** A page of the platform where the form of this code can be seen. Nothing that is sent in it is kept. */
export const previewForm = (id: string, source: string) => post<{ url: string }>(pathOf(id, "/form-preview"), { source });
export const saveCode = (id: string, version: number, sent: { source: string; change_summary?: string; user_agreed?: boolean }) => put<SavedCode>(pathOf(id, "/source"), sent, basedOn(version));
export const runTests = (id: string, source?: string) => post<TestResults>(pathOf(id, "/tests"), source === undefined ? {} : { source });

export const useFormQuestions = (id: string, source: string, enabled: boolean) =>
  useQuery({ queryKey: [...one(id), "form-questions", source], queryFn: () => post<FormQuestions>(pathOf(id, "/form-try/questions"), { source }), enabled, retry: false });

export const testsOf = (id: string) => [...one(id), "tests"];
/** What they found when they were run from the page with this code. */
export const ranOf = (id: string, source: string) => [...testsOf(id), "ran", source];
/** What the tests found when the version was saved. */
export const useTests = (id: string) => useQuery({ queryKey: testsOf(id), queryFn: () => apiFetch<TestResults>(pathOf(id, "/tests")) });

type Body = { type?: string; refusals?: Refusal[]; differences?: Difference[] } | undefined;
const bodyOf = (error: unknown): Body => (error as { body?: Body } | null)?.body;

/** Why the code was not saved, where the server said it for people. */
export const refusalsOf = (error: unknown): Refusal[] => bodyOf(error)?.refusals ?? [];

/** What it does differently, when a save waits for the person to agree to it. */
export const differencesOf = (error: unknown): Difference[] | undefined => (bodyOf(error)?.type?.endsWith(":behavior_change") ? bodyOf(error)?.differences ?? [] : undefined);
