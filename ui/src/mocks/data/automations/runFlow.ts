import type { CodePlace, RunFlow, StepRun, TimedCall } from "@/api/automations/flow";
import { detailOf } from "./details";
import { graphOf, type MockGraph } from "./graph";
import type { MockRun } from "./store";

// What a mock run did of its steps: the same for the same run.

const MS: Record<string, number> = { query: 2400, api: 380, write: 45, export: 900, notify: 60, save_state: 20, result: 5 };
const ROWS: Record<string, number> = { query: 212, export: 209 };
const REPEATED = 12;
const PAUSE = 70;

/** The call that stopped it, or the place in the code where it stopped between calls. */
function stopOf(run: MockRun, { nodes, structure }: MockGraph): Pick<RunFlow, "failed_node" | "structure_failed" | "unplaced"> {
  if (run.result !== "failed") return {};
  const { line, cause } = run.failure ?? {};
  if (line) {
    const step = nodes.find((n) => n.line === line);
    const place = structure!.nodes.find((p) => p.kind === "stop" && p.line === line);
    return step ? { failed_node: step.id } : { structure_failed: place?.id };
  }
  if (cause === "upstream") return { failed_node: nodes.find((n) => n.role === "reads")?.id };
  if (cause === "connection") return { failed_node: nodes.find((n) => n.role === "reads" && n.kind === "query" && n.line > (structure!.functions?.[1]?.line ?? 0))?.id };
  if (cause === "transient") return { structure_failed: structure!.nodes.find((p) => p.kind === "stop")?.id };
  return {};
}

/** How often a step is done: once, or once for each round of what is around it. */
function timesOf(place: CodePlace, { structure }: MockGraph): number {
  let times = 1;
  for (let box = structure!.boxes?.find((b) => b.id === place.box); box; box = structure!.boxes?.find((b) => b.id === box!.parent)) if (box.kind === "loop") times *= REPEATED;
  return times;
}

const SENT: Record<string, string> = {
  api: '{"connection": "web-shop", "method": "GET", "path": "/orders", "query": {"page": 1, "since": "2026-12-14"}}',
  query: '{"connection": "store-database", "sql": "SELECT region, sum(total) AS sales FROM orders WHERE day >= :since GROUP BY region", "params": {"since": "2026-12-14"}}',
};

export function flowOfRun(run: MockRun, source: string): RunFlow {
  const { step_names, ...graph } = graphOf(source);
  const detail = detailOf(run);
  const base: RunFlow = { run_id: run.id, version: run.version, status: detail.status, cause: detail.cause, error: detail.error ?? run.failure?.message, graph, step_names, nodes: {}, timeline: [], other_calls: [], unplaced: false, run_ms: 0, calls_truncated: false };
  if (!graph.structure || run.result === "refused" || !detail.started_at) return base;
  if (run.id === "au-region-bare") return { ...base, unplaced: true, other_calls: [{ tool: "trino_query", duration_ms: 2400, success: true }], run_ms: 4200 };
  const stop = stopOf(run, { ...graph, step_names });
  const failedAt = run.failure?.line ?? Infinity;
  const places = graph.structure.nodes.filter((p) => (stop.structure_failed ? Number(p.id.slice(2)) < Number(stop.structure_failed.slice(2)) : stop.failed_node || p.kind !== "step" || p.box || (p.line ?? 0) < failedAt));
  const nodes: Record<string, StepRun> = {};
  const timeline: TimedCall[] = [];
  let at = 120;
  for (const place of places) {
    const step = graph.nodes.find((n) => n.id === place.step);
    if (!step) continue;
    const failed = step.id === stop.failed_node;
    const now = run.result === "running" && timeline.length > 0;
    const planned = timesOf(place, { ...graph, step_names });
    const calls = failed || now ? Math.max(1, Math.floor(planned * 0.4)) : planned;
    const ms = MS[step.kind] ?? 40;
    const again = !failed && step.kind === "api" && calls > 3 ? 3 : -1;
    for (let i = 0; i < calls; i++) {
      const last = failed && i === calls - 1;
      const took = last ? 30_000 : Math.round(ms * (0.7 + ((i * 37) % 60) / 100));
      timeline.push({ node: step.id, tool: step.kind, start_ms: at, duration_ms: took, success: !last && i !== again, error: last ? run.failure?.message : i === again ? "Too many requests" : undefined, arguments: SENT[step.kind], arguments_truncated: false, response_chars: last ? undefined : 18_420 });
      at += took + (calls > 1 ? 3 : PAUSE);
    }
    nodes[step.id] = { calls, duration_ms: timeline.filter((c) => c.node === step.id).reduce((sum, c) => sum + c.duration_ms, 0), failed_calls: failed || again >= 0 ? 1 : 0, reached: true, failed, rows: ROWS[step.kind], ...(failed && { error: run.failure?.message }), ...(again >= 0 && { last_error: "Too many requests" }) };
    if (failed || (now && calls < planned) || (now && planned === 1)) break;
  }
  return { ...base, ...stop, nodes, timeline, run_ms: at + 90 };
}
