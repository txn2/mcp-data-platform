import type {
  ScriptContract,
  ScriptDryRun,
  ScriptValidation,
} from "@/api/portal/hooks/scripts";
import type { ScriptFinding } from "@/api/admin/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { dryRunOutputPhrase } from "./runFormat";
import { DidNotRun } from "./ScriptTestsView";
import { StepsByFunction } from "./StepsByFunction";

// The two answers an author gets before saving an edit
// (#1364): what the code would reach, and what happened when they ran it.
//
// Both are rendered here rather than in the editor so the editor stays the
// thing it is — a text box with a save button — and so the two results, which
// are read together, are laid out together.

// ValidationReport is what the edited source would reach, and what is wrong
// with it. The reach lists say what the edit touches — which host calls, which
// tools it invokes by name, which connections, where it writes — so a change in
// any of them is something the author notices here rather than in a run
// somebody else is watching.
export function ValidationReport({
  report,
  contract,
}: {
  report: ScriptValidation;
  contract: ScriptContract;
}) {
  // A report can fail on the validator's own findings (the source does not
  // parse or cannot run) or only on the authoring gates' (#1913), whose
  // findings carry a rule: the source runs, and a save still refuses it.
  const unparsed = report.findings.some(
    (f) => f.severity === "error" && !f.rule,
  );
  const [label, note] = report.ok
    ? ["Parses", "Nothing was executed and nothing was saved."]
    : unparsed
      ? ["Does not parse", "This cannot be saved until it parses."]
      : report.save_refusal &&
          !report.findings.some((f) => f.severity === "error")
        ? ["Not saved yet", "Saving it is refused for the reason below."]
        : [
            "Needs changes",
            "This cannot be saved until the findings below are fixed.",
          ];
  return (
    <div className="space-y-3 rounded-md border p-3">
      <div className="flex items-center gap-2">
        <Badge variant={report.ok ? "secondary" : "destructive"}>{label}</Badge>
        <span className="text-xs text-muted-foreground">{note}</span>
      </div>

      <Findings findings={report.findings} />

      {report.save_refusal && (
        <p className="text-sm text-destructive">{report.save_refusal}</p>
      )}

      <TestSummary report={report} />

      <ReachLists report={report} />

      {report.note && (
        <p className="text-xs text-muted-foreground">{report.note}</p>
      )}

      <p className="text-xs text-muted-foreground">
        This is what the EDIT reaches. Version {contract.version} keeps running
        until the edit is saved.
      </p>
    </div>
  );
}

// TestSummary is what the source's tests found (#1939, #1940) and what the
// edit does differently from the saved version (#1942), the two things a save
// runs beside the findings.
function TestSummary({ report }: { report: ScriptValidation }) {
  const tests = report.tests;
  const differences = report.differences ?? [];
  if (!tests && differences.length === 0) return null;
  return (
    <div className="space-y-1 text-sm">
      {tests && (
        <p>
          Tests: {tests.passed} passed, {tests.failed} failed. They reach{" "}
          {tests.coverage.covered} of {tests.coverage.statements} statements (
          {Math.round(tests.coverage.percent)}%)
          {tests.coverage.missed_lines.length > 0 &&
            `; not reached: lines ${tests.coverage.missed_lines.join(", ")}`}
          .
        </p>
      )}
      {tests && <DidNotRun report={tests} />}
      {tests?.tests
        .filter((t) => !t.passed && !t.not_run)
        .map((t) => (
          <p key={t.name} className="text-xs text-destructive">
            {t.name}
            {t.line ? ` (line ${t.line})` : ""}: {t.failure}
          </p>
        ))}
      {differences.length > 0 && (
        <ul className="list-disc pl-5 text-xs">
          {differences.map((d, i) => (
            <li key={`${d.kind}-${d.subject}-${i}`}>{d.detail}</li>
          ))}
        </ul>
      )}
    </div>
  );
}

// ReachLists is everything the source touches. The three that are always a fact
// about a script are always shown, including when they are empty; the two that
// only some scripts have are shown when there is something to say.
function ReachLists({ report }: { report: ScriptValidation }) {
  const tools = report.tools ?? [];
  const refreshes = report.refresh_targets ?? [];
  const libraries = (report.libraries ?? []).map((l) => `lib:${l.name}@${l.version}`);
  return (
    <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-3">
      <Reached label="Capabilities" values={report.capabilities} />
      <Reached label="Connections" values={report.connections} />
      <Reached label="Output destinations" values={report.destinations} />
      {tools.length > 0 && <Reached label="Tools" values={tools} />}
      {refreshes.length > 0 && <Reached label="Refreshes" values={refreshes} />}
      {libraries.length > 0 && <Reached label="Libraries" values={libraries} />}
      {(report.reads_state || report.saves_state) && (
        <Reached label="State" values={stateUse(report)} />
      )}
    </dl>
  );
}

// stateUse names what the source does with the state it carries between runs,
// shown only when it does something: most scripts keep none.
function stateUse(report: ScriptValidation): string[] {
  const out: string[] = [];
  if (report.reads_state) out.push("reads run.state");
  if (report.saves_state) out.push("saves with platform.save_state");
  return out;
}

// Reached is one list of what the source touches, naming the empty case rather
// than rendering a blank: "no connections" is a fact about the script.
function Reached({ label, values }: { label: string; values: string[] }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="break-words font-mono text-xs">
        {values.length === 0 ? "none" : values.join(", ")}
      </dd>
    </div>
  );
}

// Findings is the validator's complaints, each with the correction. The hint
// carries most of the value: an author writing Python at a Starlark interpreter
// needs to be told what to write instead, not that the parser disagreed.
function Findings({ findings }: { findings: ScriptFinding[] }) {
  if (findings.length === 0) return null;
  return (
    <ul className="space-y-2">
      {findings.map((f, i) => (
        <li key={`${f.line ?? 0}-${i}`} className="text-xs">
          <span className="font-medium">
            {f.severity}
            {f.line ? ` (line ${f.line})` : ""}
            {f.rule ? ` ${f.rule}` : ""}:
          </span>{" "}
          {f.message}
          {f.hint && (
            <span className="block text-muted-foreground">{f.hint}</span>
          )}
        </li>
      ))}
    </ul>
  );
}

// DryRunMetrics is what a draft cost, and the environment it ran in.
function DryRunMetrics({ result }: { result: ScriptDryRun }) {
  return (
    <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-4">
      <Metric label="Steps" value={result.metrics.steps} />
      <Metric label="Duration" value={`${result.metrics.duration_ms} ms`} />
      <Metric label="Queries" value={result.metrics.queries} />
      <Metric label="Outputs" value={result.outputs.length} />
      {result.environment && (
        <Metric label="Environment" value={result.environment} />
      )}
    </dl>
  );
}

// DryRunReport is what happened when the author ran the edit. A failed run is
// reported with the same fields a successful one is: the log is the whole
// reason to have run it.
export function DryRunReport({ result }: { result: ScriptDryRun }) {
  const failed = result.status === "failed";
  return (
    <div className="space-y-3 rounded-md border p-3">
      <div className="flex items-center gap-2">
        <Badge variant={failed ? "destructive" : "secondary"}>
          {result.status}
        </Badge>
        <span className="text-xs text-muted-foreground">{result.message}</span>
      </div>

      {failed && result.error && (
        <Alert variant="destructive">
          <AlertDescription>
            <pre className="overflow-x-auto whitespace-pre-wrap text-xs">
              {result.error}
            </pre>
          </AlertDescription>
        </Alert>
      )}

      <DryRunMetrics result={result} />

      <StepsByFunction rows={result.steps_by_function} />

      <DryRunOutputs result={result} />

      {result.recording && (
        <p className="text-xs text-muted-foreground">
          Recorded as {result.recording}: a test replays this run with
          testing.replay("{result.recording}").
        </p>
      )}

      <RefusedWrite result={result} />

      <PersistedWrites result={result} />

      {result.state && (
        <div className="space-y-1 text-xs">
          <p className="text-muted-foreground">
            {result.state_checkpoint
              ? "Would save this checkpoint for the next run to read (a dry run saves nothing):"
              : "Would save this state for the next run to read (a dry run saves nothing):"}
          </p>
          <pre className="max-h-40 overflow-auto rounded-md bg-muted p-2 font-mono">
            {JSON.stringify(result.state, null, 2)}
          </pre>
        </div>
      )}

      {result.state_discarded && (
        <div className="space-y-1 text-xs">
          <p className="text-muted-foreground">
            The run failed, so a platform run would discard this save_state; only a
            platform.checkpoint is kept when a run fails:
          </p>
          <pre className="max-h-40 overflow-auto rounded-md bg-muted p-2 font-mono">
            {JSON.stringify(result.state_discarded, null, 2)}
          </pre>
        </div>
      )}

      {result.log && (
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            Log{result.log_truncated ? " (truncated at the cap)" : ""}
          </p>
          <pre className="max-h-64 overflow-auto rounded-md bg-muted p-2 text-xs">
            {result.log}
          </pre>
        </div>
      )}
    </div>
  );
}

// RefusedWrite names the call the dry run stopped at, and what to do about it.
//
// The traceback above already carries the sentence, buried in a Starlark stack.
// This is the same fact where the author is looking, because the two failures
// they act on differently are "my script is wrong" and "my script is right and
// wants to write".
function RefusedWrite({ result }: { result: ScriptDryRun }) {
  if (!result.refused_write) return null;
  return (
    <Alert>
      <AlertDescription className="text-xs">
        This dry run stopped at{" "}
        <span className="font-mono">{result.refused_write.call}</span>, which
        persists outside the run. Tick "Write for real" to let it write and
        report what it wrote.
      </AlertDescription>
    </Alert>
  );
}

// PersistedWrites is the account a dry run with the barrier lifted owes its
// author: these calls landed, and nothing else on the page says so. Each kind
// of call is listed once with how many times it was made (#3198).
function PersistedWrites({ result }: { result: ScriptDryRun }) {
  if (result.writes.length === 0) return null;
  return (
    <div className="space-y-1 text-xs">
      <p className="text-muted-foreground">
        Persisted for real ({result.writes_total}):
      </p>
      <ul className="space-y-1">
        {result.writes.map((w) => (
          <li key={`${w.tool} ${w.call}`}>
            <span className="font-mono">{w.call}</span>
            {w.count > 1 && (
              <span className="text-muted-foreground">
                {" "}
                {w.count.toLocaleString()} times
              </span>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

// DryRunOutputs is what the run wrote, or would have. A preview names a size
// and a row count and no location, since nothing was written anywhere to link
// to; an output a run allowed to write wrote for real says so, names what it
// wrote, and names the table registered over it (#1822).
function DryRunOutputs({ result }: { result: ScriptDryRun }) {
  if (result.outputs.length === 0) return null;
  return (
    <ul className="space-y-1 text-xs">
      {result.outputs.map((o) => (
        <li key={`${o.name}-${o.destination ?? ""}`}>
          <span className="font-mono">{o.name}</span>{" "}
          {o.written ? "wrote" : "would write"} {dryRunOutputPhrase(o)}
          {o.written && o.reference ? (
            <>
              {" "}
              as <span className="font-mono">{o.reference}</span>
            </>
          ) : null}
          {o.table ? (
            <>
              , registered as <span className="font-mono">{o.table}</span>
            </>
          ) : null}
          .
        </li>
      ))}
    </ul>
  );
}

// Metric is one number the run cost, in the units every other run surface
// reports.
function Metric({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="truncate">{value}</dd>
    </div>
  );
}
