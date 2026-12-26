import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../portal/client";
import { one, pathOf } from "./keys";

// What an automation does, step by step (#3408), and what one run did of it.

export interface FlowStep {
  id: string;
  role: string;
  kind: string;
  title: string;
  subtitle?: string;
  detail?: string[];
  purpose?: string;
  line: number;
  end_line?: number;
  loops?: string[];
  wrapper?: string;
  computed?: boolean;
  /** Compared with another version. */
  change?: string;
  was?: { title: string; subtitle?: string; purpose?: string; detail?: string[] };
}

/** A place in the code: where it starts, decides, does a step, stops. */
export interface CodePlace {
  id: string;
  kind: string;
  label?: string;
  /** What its author wrote about it. */
  caption?: string;
  line?: number;
  /** The step that is done here. */
  step?: string;
  box?: string;
}

export interface FlowGraph {
  ok: boolean;
  findings?: { line?: number; message: string; hint?: string; severity?: string }[];
  nodes: FlowStep[];
  edges: { from: string; to: string; kind?: string; via?: string[] }[];
  params?: { name: string; line?: number; reaches?: string[]; decides?: boolean }[];
  lines?: number;
  truncated?: boolean;
  /** Of a library, which has no steps of its own. */
  library?: { functions: { name: string; params?: string; doc?: string; line: number }[]; load?: string };
  structure?: {
    nodes: CodePlace[];
    edges: { from: string; to: string; label?: string }[];
    boxes?: { id: string; kind: string; label?: string; caption?: string; line?: number; parent?: string }[];
    functions?: { name: string; line: number; end_line: number }[];
    truncated?: boolean;
  };
}

/** A step in words: what it does, and where. */
export interface StepWords {
  name: string;
  on?: string;
  connection?: string;
}

export interface VersionFlow extends FlowGraph {
  version: number;
  step_names?: Record<string, StepWords>;
}

export interface StepRun {
  calls?: number;
  failed_calls?: number;
  planned_calls?: number;
  duration_ms?: number;
  rows?: number;
  outputs?: number;
  reached?: boolean;
  failed?: boolean;
  error?: string;
  last_error?: string;
}

export interface TimedCall {
  node?: string;
  tool: string;
  start_ms: number;
  duration_ms: number;
  success?: boolean;
  planned?: boolean;
  error?: string;
  /** What was sent, shortened. Text from outside. */
  arguments?: string;
  arguments_truncated?: boolean;
  response_chars?: number;
}

export interface RunFlow {
  run_id: string;
  version: number;
  status: string;
  cause?: string;
  error?: string;
  graph: FlowGraph;
  nodes: Record<string, StepRun>;
  step_names?: Record<string, StepWords>;
  failed_node?: string;
  structure_failed?: string;
  /** It is not known at which step it stopped. */
  unplaced?: boolean;
  other_calls?: { tool: string; duration_ms?: number; success?: boolean; error?: string }[];
  timeline: TimedCall[];
  run_ms?: number;
  calls_truncated?: boolean;
}

/** The steps of a version. Compared with another, each says what is different. */
export const useVersionFlow = (id: string, version: number | undefined, compared?: number) =>
  useQuery({
    queryKey: [...one(id), "flow", version, compared],
    queryFn: () => apiFetch<VersionFlow>(pathOf(id, `/versions/${version}/graph${compared ? `?compare=${compared}` : ""}`)),
    enabled: version !== undefined,
    retry: false,
  });

const LIVE = 5_000;

/** What a run did, asked for again while it goes on. */
export const useRunFlow = (id: string, run: string | undefined) =>
  useQuery({
    queryKey: [...one(id), "run", run, "flow"],
    queryFn: () => apiFetch<RunFlow>(pathOf(id, `/runs/${encodeURIComponent(run!)}/flow`)),
    enabled: Boolean(run),
    refetchInterval: ({ state }) => (state.data?.status === "running" || state.data?.status === "pending" ? LIVE : false),
  });
