import { useEffect, useState, type ReactNode } from "react";
import {
  RUN_PAGE_SIZE,
  isRunInFlight,
  useCancelScriptRun,
  useScriptRun,
  useScriptRuns,
} from "@/api/portal/hooks/scripts";
import type { ScriptRun, ScriptRunDetail } from "@/api/portal/hooks/scripts";
import { RecordingLeavesOutArguments } from "@/components/ArgumentsNotKept";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatDuration } from "@/lib/formatDuration";
import {
  causeNote,
  formatBytes,
  formatWhen,
  livenessNote,
  outputLink,
  progressText,
  runProduced,
  runWhen,
  successRate,
  summarize,
} from "./runFormat";
import { RunAttempts, RunHolder } from "./ScriptRunAttempts";
import { IncompleteBadge } from "@/components/IncompleteBadge";
import { RunEnvironmentCell, hasEnvironments, runColumns } from "./RunEnvironment";
import { truncationLabel } from "@/lib/truncation";
import { RunLooked } from "./ScriptRunLooked";
import { RunSteps, RunStatus, RunTriggerLine } from "./ScriptRunPlan";
import { ScriptRunPosts } from "./ScriptRunPosts";

// ScriptRunHistory is the refresh history of one script: every run, what
// triggered it, how it ended, and what it produced. A recurring script writes
// new versions of the SAME portal asset rather than a new asset each time, so
// this list read next to that asset's version history is the whole story of
// what the dashboard has been showing.
//
// It sits directly under the source (#1406), because an error here is answered
// by the text above it, and nothing in it holds the page open sideways: every
// cell that can carry a long message wraps instead.

// RUN_COLUMNS is the width of the run table, named once so the error line and
// the expanded detail keep spanning all of it.
// On a phone the status is beside the time, and there is one column less.
const RUN_COLUMNS = 4;

export function ScriptRunHistory({
  scriptId,
  openRunId = null,
  onNavigate,
  setting,
  mayChange = false,
}: {
  scriptId: string;
  /** mayChange is whether the reader may change the script, so may mark its
   * failed runs as looked at (#3170). */
  mayChange?: boolean;
  /** setting is the owner's control over how runs start, drawn above the
   * history it governs (#1986). */
  setting?: ReactNode;
  /** openRunId is a run named by the address, opened without a click (#1405):
   * a link from the cross-script listing lands on the run it named rather than
   * on a history the reader has to find it in again. */
  openRunId?: string | null;
  onNavigate: (path: string) => void;
}) {
  const { data, isLoading, error } = useScriptRuns(scriptId, true);
  const [openRun, setOpenRun] = useState<string | null>(openRunId);
  // A run named by the address is opened whenever the address names a
  // different one, not only on the first mount: following one link and then
  // another leaves this section mounted, and a run that stayed closed because
  // the section happened to already exist is the same defect as one that never
  // opened. Nothing here fights a reader's clicks, because the address does not
  // change when they open a row.
  useEffect(() => {
    if (openRunId) setOpenRun(openRunId);
  }, [openRunId]);
  const runs = data?.data ?? [];

  return (
    <SectionCard
      title="Run history"
      action={<RunSummaryLine runs={runs} />}
    >
      {setting}
      <HistoryState isLoading={isLoading} failed={!!error} empty={runs.length === 0} />
      {runs.length > 0 && (
        <RunTable
          runs={runs}
          scriptId={scriptId}
          openRun={openRun}
          onOpenRun={setOpenRun}
          onNavigate={onNavigate}
          mayChange={mayChange}
        />
      )}
      {runs.length >= RUN_PAGE_SIZE && (
        <p className="pt-2 text-xs text-muted-foreground">
          Showing the {RUN_PAGE_SIZE} most recent runs. Older ones are kept until this
          deployment's retention window ends, and an agent reads them with manage_script.
        </p>
      )}
    </SectionCard>
  );
}

// HistoryState is what the section says before it has runs to show: still
// loading, could not be read, or a script that has never run — which are three
// different statements and are kept apart here so the section above cannot
// render two of them at once.
function HistoryState({
  isLoading,
  failed,
  empty,
}: {
  isLoading: boolean;
  failed: boolean;
  empty: boolean;
}) {
  if (isLoading) {
    return <p className="text-sm text-muted-foreground">Loading runs...</p>;
  }
  if (failed) {
    return (
      <p className="text-sm text-muted-foreground">This script's runs could not be loaded.</p>
    );
  }
  if (!empty) return null;
  return (
    <p className="text-sm text-muted-foreground">
      This script has never run. A run happens when its schedule fires or when someone
      asks for one, and a run always executes a saved version.
    </p>
  );
}

// RunTable is the history itself, once there is one to draw. It is its own
// component so the section above it stays the three states a history has —
// loading, never run, and drawn — rather than those plus a table.
function RunTable({
  runs,
  scriptId,
  openRun,
  onOpenRun,
  onNavigate,
  mayChange,
}: {
  runs: ScriptRun[];
  scriptId: string;
  openRun: string | null;
  onOpenRun: (runId: string | null) => void;
  onNavigate: (path: string) => void;
  mayChange: boolean;
}) {
  const phone = useIsMobile();
  const withEnvironment = hasEnvironments(runs);
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Run</TableHead>
          {!phone && <TableHead>Status</TableHead>}
          {withEnvironment && <TableHead>Environment</TableHead>}
          <TableHead>Duration</TableHead>
          <TableHead>Produced</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {runs.map((run) => (
          <RunRows
            key={run.id}
            run={run}
            scriptId={scriptId}
            open={openRun === run.id}
            onToggle={() => onOpenRun(openRun === run.id ? null : run.id)}
            onNavigate={onNavigate}
            mayChange={mayChange}
            withEnvironment={withEnvironment}
          />
        ))}
      </TableBody>
    </Table>
  );
}

function RunRows({
  run,
  scriptId,
  open,
  onToggle,
  onNavigate,
  mayChange,
  withEnvironment,
}: {
  run: ScriptRun;
  scriptId: string;
  open: boolean;
  onToggle: () => void;
  onNavigate: (path: string) => void;
  mayChange: boolean;
  withEnvironment: boolean;
}) {
  const phone = useIsMobile();
  const columns = runColumns(RUN_COLUMNS, phone, withEnvironment);
  return (
    <>
      {/* The row opens the run, as every other expandable row in the portal
          does. A run's log is the reason anyone comes here, so it should not
          be behind a second target. */}
      <TableRow className="cursor-pointer" onClick={onToggle}>
        {/* When it ran, with what triggered it and which version ran as its
            qualifiers: the version is the same number down the whole column, so
            neither earns a column at the width this page has. How it ended is a
            column of its own, and beside the time where there is no room for one. */}
        <TableCell>
          <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
            {phone && <RunStatus run={run} />}
            <span className="text-xs">{runWhen(run)}</span>
          </div>
          <RunTriggerLine run={run} scriptId={scriptId} onNavigate={onNavigate} />
          <RunProgressLine run={run} />
        </TableCell>
        {!phone && (
          <TableCell className="whitespace-normal">
            <span className="flex flex-wrap gap-1">
              <RunStatus run={run} />
            </span>
          </TableCell>
        )}
        {withEnvironment && <RunEnvironmentCell run={run} />}
        <TableCell className="text-xs whitespace-nowrap tabular-nums">
          {run.duration_ms > 0 ? formatDuration(run.duration_ms) : "—"}
        </TableCell>
        <TableCell className="text-xs whitespace-normal">{runProduced(run)}</TableCell>
      </TableRow>
      {run.error && !open && (
        <TableRow>
          {/* The reason a run failed is the whole reason to open this history,
              so it wraps to as many lines as it needs. A table cell does not
              wrap by default, which put a Starlark traceback on one line and
              left the page scrolling sideways to read it (#1406). */}
          <TableCell
            colSpan={columns}
            className="pt-0 text-xs break-words whitespace-normal text-red-700 dark:text-red-300"
          >
            {run.error}
            {causeNote(run) && (
              <div className="pt-1 text-muted-foreground">{causeNote(run)}</div>
            )}
          </TableCell>
        </TableRow>
      )}
      {open && (
        <TableRow>
          <TableCell colSpan={columns} className="bg-muted/30 whitespace-normal">
            <RunDetail scriptId={scriptId} runId={run.id} onNavigate={onNavigate} mayChange={mayChange} />
          </TableCell>
        </TableRow>
      )}
    </>
  );
}

// RunSummaryLine is what this stretch of history adds up to: how the script
// has actually been going, rather than leaving a reader to count badges. It
// states the window it was computed over, because a success rate without one is
// not a number anybody can act on.
function RunSummaryLine({ runs }: { runs: ScriptRun[] }) {
  if (runs.length === 0) return null;
  const summary = summarize(runs);
  const rate = successRate(summary);
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      {rate !== undefined && (
        <span>
          <span className="text-foreground tabular-nums">{rate}%</span> succeeded over the last{" "}
          {summary.total} {summary.total === 1 ? "run" : "runs"}
        </span>
      )}
      {summary.failed > 0 && (
        <span className="text-red-700 dark:text-red-300">
          {summary.failed} failed
        </span>
      )}
      {summary.skipped > 0 && <span>{summary.skipped} skipped</span>}
      {summary.canceled > 0 && <span>{summary.canceled} canceled</span>}
      {summary.waiting > 0 && <span>{summary.waiting} waiting</span>}
      {summary.unapproved > 0 && <span>{summary.unapproved} not approved</span>}
      {summary.medianMs > 0 && <span>median {formatDuration(summary.medianMs)}</span>}
    </span>
  );
}

// RunDetail is one run's own account of itself: what it was given, what it
// wrote, and what it printed while working. The log is bounded at capture
// time, so showing it whole is bounded too.
function RunDetail({
  scriptId,
  runId,
  onNavigate,
  mayChange,
}: {
  scriptId: string;
  runId: string;
  onNavigate: (path: string) => void;
  mayChange: boolean;
}) {
  const { data: run, isLoading, error } = useScriptRun(scriptId, runId);
  if (isLoading) return <p className="text-xs text-muted-foreground">Loading run...</p>;
  if (error || !run) {
    return <p className="text-xs text-muted-foreground">This run could not be loaded.</p>;
  }
  const looked = <RunLooked scriptId={scriptId} run={run} mayChange={mayChange} />;
  if (run.withheld) {
    return (
      <WithheldRunDetail run={run} looked={looked} plan={<RunSteps run={run} scriptId={scriptId} onNavigate={onNavigate} />} />
    );
  }
  return (
    <div className="space-y-3">
      <RunControl scriptId={scriptId} run={run} />
      <RunSteps run={run} scriptId={scriptId} onNavigate={onNavigate} />
      <RunHolder run={run} />
      <RunFacts run={run} />
      <RecordingLeavesOutArguments connections={run.arguments_not_kept_on} />
      {run.error && (
        <pre className="overflow-x-auto rounded-md border border-red-500/30 bg-red-500/5 p-3 font-mono text-xs whitespace-pre-wrap text-red-700 dark:text-red-300">
          {run.error}
        </pre>
      )}
      {causeNote(run) && <p className="text-xs text-muted-foreground">{causeNote(run)}</p>}
      {looked}
      <RunAttempts run={run} />
      <RunResult run={run} />
      <RunOutputs run={run} onNavigate={onNavigate} />
      <ScriptRunPosts scriptId={scriptId} runId={run.id} onNavigate={onNavigate} />
      <RunLog run={run} />
    </div>
  );
}

// WithheldRunDetail is a run read by someone who neither owns its script nor
// asked for the run (#1994): how it went, what it cost and why it failed, and
// none of what it was given, printed or wrote.
function WithheldRunDetail({ run, looked, plan }: { run: ScriptRunDetail; looked: ReactNode; plan: ReactNode }) {
  return (
    <div className="space-y-3">
      {plan}
      <dl className="grid gap-x-6 gap-y-2 text-xs sm:grid-cols-3">
        <div>
          <dt className="text-muted-foreground">Computed against</dt>
          <dd>{formatWhen(run.fire_time)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">Cost</dt>
          <dd>
            {run.metrics.steps} steps · {run.metrics.queries} queries · {run.metrics.exports} exports
          </dd>
        </div>
      </dl>
      {run.error && (
        <pre className="overflow-x-auto rounded-md border border-red-500/30 bg-red-500/5 p-3 font-mono text-xs whitespace-pre-wrap text-red-700 dark:text-red-300">
          {run.error}
        </pre>
      )}
      {causeNote(run) && <p className="text-xs text-muted-foreground">{causeNote(run)}</p>}
      {looked}
      <p className="text-xs text-muted-foreground">
        What this run was given, printed and wrote is the script owner's and an
        administrator's.
      </p>
    </div>
  );
}

// RunProgressLine is how far a run still in flight has got, from its latest
// platform.progress report (#1847), and whether somebody has asked it to stop.
// A finished run's last report stays in its detail rather than on the row:
// its status already says how it ended.
function RunProgressLine({ run }: { run: ScriptRun }) {
  if (!isRunInFlight(run)) return null;
  const text = progressText(run.progress);
  const note = livenessNote(run);
  if (!text && !run.cancel_requested && !note) return null;
  return (
    <div className="text-xs break-words whitespace-normal text-muted-foreground">
      {run.cancel_requested ? "Stopping" + (text ? ` · ${text}` : "") : text}
      {note && <div className="text-amber-700 dark:text-amber-300">{note}</div>}
    </div>
  );
}

// RunControl is what can still be done to a run: stop it while it is queued or
// executing (#1847). A queued run never starts; an executing one ends
// canceled within seconds, keeping what it already wrote. Once asked, the
// control says so instead of offering to ask again.
function RunControl({ scriptId, run }: { scriptId: string; run: ScriptRunDetail }) {
  const cancel = useCancelScriptRun(scriptId);
  if (!isRunInFlight(run)) return null;
  const progress = progressText(run.progress);
  return (
    <div className="flex flex-wrap items-center gap-3 text-xs">
      {progress && <span className="text-foreground">{progress}</span>}
      {run.cancel_requested || cancel.isSuccess ? (
        <span className="text-muted-foreground">
          Stopping{run.cancel_requested_by ? `, as ${run.cancel_requested_by} asked` : ""}. The run
          ends canceled within seconds and keeps what it already wrote.
        </span>
      ) : (
        <Button
          size="sm"
          variant="outline"
          disabled={cancel.isPending}
          onClick={(e) => {
            e.stopPropagation();
            cancel.mutate(run.id);
          }}
        >
          {run.status === "pending" ? "Cancel run" : "Stop run"}
        </Button>
      )}
      {cancel.isError && (
        <span className="text-red-700 dark:text-red-300">The run could not be stopped.</span>
      )}
    </div>
  );
}

// RunResult is the value the run handed back with platform.result (#1845):
// the answer a caller running the script for data came for.
function RunResult({ run }: { run: ScriptRunDetail }) {
  if (run.result === undefined) return null;
  return (
    <div className="space-y-1">
      <p className="text-xs text-muted-foreground">Result</p>
      <pre className="max-h-60 overflow-auto rounded-md border bg-background p-3 font-mono text-xs whitespace-pre-wrap">
        {JSON.stringify(run.result, null, 2)}
      </pre>
    </div>
  );
}

function RunFacts({ run }: { run: ScriptRunDetail }) {
  const params = Object.entries(run.params ?? {});
  return (
    <dl className="grid gap-x-6 gap-y-2 text-xs sm:grid-cols-3">
      <div>
        <dt className="text-muted-foreground">Requested by</dt>
        <dd>{run.requested_by || "the schedule"}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Computed against</dt>
        <dd>{formatWhen(run.fire_time)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Cost</dt>
        <dd>
          {run.metrics.steps} steps · {run.metrics.queries} queries · {run.metrics.exports} exports
          {(run.metrics.peak_memory_bytes ?? 0) > 0 &&
            ` · peak ${formatBytes(run.metrics.peak_memory_bytes ?? 0)} held`}
        </dd>
      </div>
      <div className="sm:col-span-3">
        <dt className="text-muted-foreground">Parameters</dt>
        <dd className="font-mono break-words">
          {params.length === 0
            ? "none"
            : params.map(([k, v]) => `${k}=${String(v)}`).join(", ")}
        </dd>
      </div>
      <RunStateFacts run={run} />
    </dl>
  );
}

// StateSavedLabel names what the run saved: its last checkpoint, or its
// save_state (#2003).
function StateSavedLabel({ run }: { run: ScriptRunDetail }) {
  const revision = run.state_revision_written ?? "?";
  return run.state_checkpoint ? (
    <>Checkpoint saved (revision {revision})</>
  ) : (
    <>State saved (revision {revision})</>
  );
}

// RunStateFacts is the state half of a run's own account (#1537): what it
// read, which is an input of the run beside its parameters, and what it saved.
// A run that read nothing and saved nothing says nothing here, because most
// scripts keep no state and a row of "{}" on every run would be noise.
function RunStateFacts({ run }: { run: ScriptRunDetail }) {
  const read = run.state_read ?? {};
  const readSomething = Object.keys(read).length > 0 || (run.state_revision ?? 0) > 0;
  if (!readSomething && !run.state_written) return null;
  return (
    <>
      <div className="sm:col-span-3">
        <dt className="text-muted-foreground">State read (revision {run.state_revision ?? 0})</dt>
        <dd className="font-mono break-words">{JSON.stringify(read)}</dd>
      </div>
      {run.state_written && (
        <div className="sm:col-span-3">
          <dt className="text-muted-foreground">
            <StateSavedLabel run={run} />
          </dt>
          <dd className="font-mono break-words">{JSON.stringify(run.state_written)}</dd>
        </div>
      )}
    </>
  );
}

// RunOutputs names what the run wrote. An asset the platform still serves is a
// link; an object delivered to a bucket is not, because the bytes left the
// platform and nothing here will serve them back.
function RunOutputs({
  run,
  onNavigate,
}: {
  run: ScriptRunDetail;
  onNavigate: (path: string) => void;
}) {
  const outputs = run.outputs ?? [];
  if (outputs.length === 0) {
    return <p className="text-xs text-muted-foreground">This run produced no output.</p>;
  }
  return (
    <ul className="space-y-1 text-xs">
      {outputs.map((output) => {
        const link = outputLink(output);
        return (
          <li key={`${output.name}-${output.destination ?? "portal"}`} className="flex items-center gap-2">
            {link.href ? (
              <button
                className="text-primary underline-offset-4 hover:underline"
                onClick={() => onNavigate(link.href!)}
              >
                {link.label}
              </button>
            ) : (
              <span className="font-medium">{link.label}</span>
            )}
            <span className="text-muted-foreground">{link.detail}</span>
            {output.truncated && (
              <IncompleteBadge
                className="px-1.5"
                title={truncationLabel(
                  output.limit_applied
                    ? { limit: output.limit_applied, unit: output.limit_unit ?? "rows", source: output.limit_source ?? "" }
                    : null,
                )}
              />
            )}
          </li>
        );
      })}
    </ul>
  );
}

function RunLog({ run }: { run: ScriptRunDetail }) {
  if (!run.log) {
    return (
      <p className="text-xs text-muted-foreground">
        {isRunInFlight(run) ? "Nothing printed yet." : "This run printed nothing."}
      </p>
    );
  }
  return (
    <div className="space-y-1">
      <pre className="max-h-80 overflow-auto rounded-md border bg-background p-3 font-mono text-xs whitespace-pre-wrap">
        {run.log}
      </pre>
      {run.log_truncated && (
        <p className="text-xs text-muted-foreground">
          The log was truncated at capture: anything larger than a log belongs in an output.
        </p>
      )}
    </div>
  );
}
