// The two checks an author runs against an edit before saving it (#1364):
// validate, which parses and reports what the source would reach, and the dry
// run, which executes it as the author.
//
// They live apart from the rest of the script hooks because they are the only
// pair that acts on text the server has not seen: everything else in scripts.ts
// addresses a saved record.
import { useMutation } from "@tanstack/react-query";
import type { ScriptDryRunOutput, ScriptFinding } from "@/api/admin/types";
import { apiFetch } from "../client";

// ScriptValidation is what an edited source would reach, and what is wrong with
// it (#1364). It executes nothing.
export interface ScriptValidation {
  ok: boolean;
  findings: ScriptFinding[];
  capabilities: string[];
  connections: string[];
  // Where this script's OUTPUTS go: what platform.export writes to, plus the
  // portal for an export naming none. Not every byte the script can move — a
  // write made through platform.call is read in tools instead.
  destinations: string[];
  // The tool names the source passes to platform.call literally. The persona
  // filter decides what a run may call; this is what the source does call.
  tools?: string[];
  // The output names platform.publish_data refreshes: which asset's data
  // region this source rewrites.
  refresh_targets?: string[];
  dynamic_connections: boolean;
  dynamic_destinations: boolean;
  dynamic_refresh_targets?: boolean;
  // dynamic_tools is true when a call computes the tool it invokes, which
  // shortens the tool list. A computed argument set shortens connections.
  dynamic_tools?: boolean;
  // reads_state and saves_state say what the source does with the state a
  // script carries between runs (#1537): run.state on the way in,
  // platform.save_state on the way out.
  reads_state?: boolean;
  saves_state?: boolean;
  // library is true when the source defines no main() and so is a library
  // (#1941); libraries is the library versions it loads.
  library?: boolean;
  libraries?: { name: string; version: number }[];
  note?: string;
  // save_refusal is why saving this source would be refused (#1939, #1942),
  // absent when a save would go through; tests is the report of its tests and
  // differences what it does differently from the saved version.
  save_refusal?: string;
  tests?: ScriptTestReport;
  differences?: ScriptBehaviorDifference[];
}

// ScriptTestReport is what a source's test_* functions found (#1939, #1940).
export interface ScriptTestReport {
  tests: {
    name: string;
    passed: boolean;
    recording?: string;
    /** The test could not be given the database it asks for (#2937). */
    not_run?: boolean;
    failure?: string;
    line?: number;
    /** The interpreter steps the test's execution spent (#3010). */
    steps?: number;
  }[];
  passed: number;
  failed: number;
  coverage: {
    statements: number;
    covered: number;
    percent: number;
    missed_lines: number[];
  };
}

// ScriptBehaviorDifference is one thing an edit does differently from the
// saved version (#1942): in a recorded run replayed through both, or in what
// the edit reaches. detail is the sentence the person agreeing reads.
export interface ScriptBehaviorDifference {
  run?: string;
  kind: string;
  subject: string;
  detail: string;
}

// useValidateScriptSource parses an edit and reports what it would reach.
// Nothing is stored, so nothing is invalidated.
export function useValidateScriptSource(scriptID: string) {
  return useMutation({
    mutationFn: (source: string) =>
      apiFetch<ScriptValidation>(`/scripts/${scriptID}/validate`, {
        method: "POST",
        body: JSON.stringify({ source }),
      }),
  });
}

// ScriptDryRun is one draft execution as the editor reports it. A failed run
// answers with the same fields a successful one does: the log is the whole
// reason to have run it.
export interface ScriptDryRun {
  run_id: string;
  status: string;
  // environment is the application environment whose tables and variables the
  // run read, absent for a script in no application (#3068).
  environment?: string;
  error?: string;
  log?: string;
  log_truncated?: boolean;
  metrics: {
    steps: number;
    duration_ms: number;
    queries: number;
    exports: number;
  };
  outputs: ScriptDryRunOutput[];
  // state is the object the source would have saved with platform.save_state,
  // absent when it saved none. The draft persists it no more than an output.
  state?: Record<string, unknown>;
  // state_checkpoint is true when state is the run's last platform.checkpoint
  // rather than a save_state (#2003).
  state_checkpoint?: boolean;
  // state_discarded is the save_state of a draft that failed, which a platform
  // run discards (#2002).
  state_discarded?: Record<string, unknown>;
  // writes are the calls that persisted for real, each once with how many
  // times it was made (#3198), empty unless the run was asked to write. Those
  // calls landed, and this is the only place the response says so.
  // writes_total is how many there were.
  writes: ScriptDryRunWriteCount[];
  writes_total: number;
  // refused_write is the call the write barrier stopped, absent when it stopped
  // none. At most one: the refusal ends the run.
  refused_write?: ScriptDryRunWrite;
  message: string;
  // recording is the id a test replays this dry run's host calls by,
  // testing.replay("<recording>") (#1939).
  recording?: string;
  // steps_by_function is the functions that spent the most of the run's
  // steps, most first, each counting its own steps (#3010).
  steps_by_function?: ScriptStepsByFunction[];
}

// ScriptStepsByFunction is one function's share of a run's steps (#3010): its
// name, the loaded library it is defined in (empty for the script's own), the
// times it was called and the steps it spent itself.
export interface ScriptStepsByFunction {
  function: string;
  file?: string;
  line: number;
  calls: number;
  steps: number;
}

// ScriptDryRunWrite is one persisting platform.call: the tool, and the action
// or method that made it a write.
export interface ScriptDryRunWrite {
  tool: string;
  call: string;
}

// ScriptDryRunWriteCount is one persisting call and how many times it was made.
export interface ScriptDryRunWriteCount extends ScriptDryRunWrite {
  count: number;
}

// useDryRunScript executes an edit as the caller. It introduces no authority:
// the run is the caller's own session, their persona and their audit trail, so
// it reaches exactly what they reach.
//
// It persists nothing unless allowWrites is set: platform.export reports the
// shape of each output instead of writing it, and a platform.call that would
// persist is refused and named in refused_write. With allowWrites the run
// writes for real and reports every write it made.
export function useDryRunScript(scriptID: string) {
  return useMutation({
    mutationFn: (input: {
      source: string;
      params: Record<string, unknown>;
      allow_writes?: boolean;
    }) =>
      apiFetch<ScriptDryRun>(`/scripts/${scriptID}/dry-run`, {
        method: "POST",
        body: JSON.stringify(input),
      }),
  });
}
