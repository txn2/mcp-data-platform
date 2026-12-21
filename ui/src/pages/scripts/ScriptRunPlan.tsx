import { useApproval, type ApprovalRequest, type PlanResult } from "@/api/portal/hooks/approvals";
import { useScriptRun, useScriptRuns, type RunFile, type RunPlanCounts, type ScriptRun } from "@/api/portal/hooks/scripts";
import { Badge } from "@/components/ui/badge";
import { pathOfRef } from "@/lib/entityRefs";
import { formatDuration } from "@/lib/formatDuration";
import { requestPath } from "@/pages/approvals/ApprovalViews";
import { countOf, resultWords } from "@/pages/approvals/planWords";
import { awaitedFile, formatWhen, runBadge, runTriggerLabel } from "./runFormat";
import { LookedAtBadge } from "./ScriptRunLooked";

// A run that stopped until somebody approved something, step by step: one whose
// writes a policy planned (#2438), what it worked out, who was asked and what
// they said, and the run that sent it; and one that needs a version of a file
// approved before it reads it (#2439). Each links to the next. The counts are on the run for everyone who may see it; who decided is
// the request's, read by the people who may read that.

type Navigate = (path: string) => void;

// StatusBadge is a run's status, its first letter raised as a badge reads.
function StatusBadge({ run }: { run: ScriptRun }) {
  const badge = runBadge(run);
  return (
    <Badge variant={badge.variant}>
      <span className="inline-block first-letter:uppercase">{badge.label}</span>
    </Badge>
  );
}

/** RunStatus is how a run ended, and whether somebody looked at a failure. */
export function RunStatus({ run }: { run: ScriptRun }) {
  return (
    <>
      <StatusBadge run={run} />
      <LookedAtBadge run={run} />
    </>
  );
}

/** RunTriggerLine is what started a run, naming the run whose approval did, or
 * the new version of a file. */
export function RunTriggerLine({ run, scriptId, onNavigate }: { run: ScriptRun; scriptId: string; onNavigate: Navigate }) {
  return (
    <div className="text-xs whitespace-normal text-muted-foreground">
      {run.continues_run_id ? (
        <>
          Approval of <RunLink scriptId={scriptId} runId={run.continues_run_id} onNavigate={onNavigate} />
        </>
      ) : run.data ? (
        `New version of ${run.data.name}, v${run.data.version}`
      ) : (
        runTriggerLabel(run.trigger)
      )}{" "}
      · {run.data && !run.continues_run_id && "automation "}v{run.version}
    </div>
  );
}

function RunLink({ scriptId, runId, onNavigate }: { scriptId: string; runId: string; onNavigate: Navigate }) {
  return (
    <button
      type="button"
      className="break-all text-primary hover:underline"
      onClick={(e) => {
        e.stopPropagation();
        onNavigate(`/automations/${scriptId}/runs/${runId}`);
      }}
    >
      {runId}
    </button>
  );
}

/** RunSteps is what an open run waited on, step by step; nothing for one that waited on nothing. */
export function RunSteps(props: { run: ScriptRun; scriptId: string; onNavigate: Navigate }) {
  const file = awaitedFile(props.run);
  return file ? <FileSteps {...props} file={file} /> : <PlanSteps {...props} />;
}

// FileSteps is a run that stopped at a version of a file that was not approved,
// what came of asking, and the run that went on from there.
function FileSteps({ run, scriptId, file, onNavigate }: { run: ScriptRun; scriptId: string; file: RunFile; onNavigate: Navigate }) {
  const { data: request } = useApproval(run.request_id ?? "");
  const runs = useScriptRuns(scriptId, run.status === "approved");
  const next = runs.data?.data.find((r) => r.continues_run_id === run.id);
  const path = pathOfRef(file.reference);
  return (
    <ol className="list-decimal space-y-1 pl-4 text-xs" data-testid="run-file">
      <li>
        {run.status === "waiting" ? "Needs" : "Needed"}{" "}
        {path ? (
          <button type="button" className="text-left break-all text-primary hover:underline" onClick={() => onNavigate(path)}>
            {file.name}
          </button>
        ) : (
          file.name
        )}{" "}
        version {file.version} approved
      </li>
      <li>
        <Answer run={run} request={request} onNavigate={onNavigate} />
      </li>
      {next && (
        <li>
          Run <RunLink scriptId={scriptId} runId={next.id} onNavigate={onNavigate} /> started <StatusBadge run={next} />
        </li>
      )}
    </ol>
  );
}

// PlanSteps is a run's plan; nothing for a run no policy planned.
function PlanSteps({ run, scriptId, onNavigate }: { run: ScriptRun; scriptId: string; onNavigate: Navigate }) {
  const { data: request } = useApproval(run.request_id ?? "");
  if (!run.plan) return null;
  const first = planSentence(run.plan, run.status, request?.connection);
  const waited = WAITED.has(run.status);
  if (!waited) return first ? <p className="text-xs" data-testid="run-plan">{first}</p> : null;
  return (
    <ol className="list-decimal space-y-1 pl-4 text-xs" data-testid="run-plan">
      {first && <li>{first}</li>}
      <li>
        <Answer run={run} request={request} onNavigate={onNavigate} />
      </li>
      {request?.plan?.result && (
        <li>
          <SentBy result={request.plan.result} scriptId={scriptId} onNavigate={onNavigate} />
        </li>
      )}
    </ol>
  );
}

const WAITED = new Set(["waiting", "approved", "declined", "withdrawn", "expired"]);

// planSentence is what the run itself worked out and did about it, "" for one
// that only sent what another planned.
function planSentence(p: RunPlanCounts, status: string, connection?: string): string {
  const planned = `${countOf(p.calls ?? 0, "call")} and ${countOf(p.items ?? 0, "item")}`;
  if (p.approved) return p.calls ? `Reached what was approved, ${sentWords(p)}, and asked again for ${planned}.` : "";
  if (WAITED.has(status)) return waitedSentence(p, planned, connection);
  return status === "succeeded" && p.calls ? `Planned ${planned}, under every limit, then sent ${p.calls === 1 ? "it" : "them"}.` : "";
}

function sentWords(p: RunPlanCounts): string {
  return `${countOf(p.sent, "call")} and ${countOf(p.sent_items, "item")}`;
}

// waitedSentence is a run that stopped with its plan held. One that calls no
// connection planned files, messages or statements.
function waitedSentence(p: RunPlanCounts, planned: string, connection?: string): string {
  const rest = p.sent > 0 ? `It had sent ${sentWords(p)}.` : "Nothing was sent.";
  if (!p.calls) return `Planned what it would write. ${rest}`;
  return `Planned ${planned}${connection ? ` to ${connection}` : ""}. ${rest}`;
}

// ENDED is how an answered request's outcome reads, as its link.
const ENDED: Record<string, string> = { approved: "Approved", declined: "Declined", withdrawn: "Withdrawn", expired: "Expired" };

// Answer is who was asked, or what they said. A reader who may not read the
// request is told what came of it and not by whom.
function Answer({ run, request: r, onNavigate }: { run: ScriptRun; request?: ApprovalRequest; onNavigate: Navigate }) {
  if (run.status === "waiting") {
    return (
      <>
        Waiting for <RequestLink id={run.request_id} text={asked(r)} onNavigate={onNavigate} />
        {r?.expires_at ? ` until ${formatWhen(r.expires_at)}` : ""}
      </>
    );
  }
  return (
    <>
      <RequestLink id={run.request_id} text={ENDED[run.status] ?? run.status} onNavigate={onNavigate} />
      {run.status === "expired" ? ". Nobody decided it in time." : r && decisionWords(r)}
    </>
  );
}

// RequestLink opens the request a run waited on, for a reader who has its id.
function RequestLink({ id, text, onNavigate }: { id?: string; text: string; onNavigate: Navigate }) {
  if (!id) return <>{text}</>;
  return (
    <button
      type="button"
      className="text-primary hover:underline"
      onClick={(e) => {
        e.stopPropagation();
        onNavigate(requestPath(id));
      }}
    >
      {text}
    </button>
  );
}

// decisionWords are who decided a request, when, and what they said.
function decisionWords(r: ApprovalRequest): string {
  const by = r.decided_by ? ` by ${r.decided_by}` : "";
  const at = r.decided_at ? `, ${formatWhen(r.decided_at)}` : "";
  return `${by}${at}${r.decision_comment ? `: “${r.decision_comment}”` : ""}`;
}

// asked names who may decide what a run waits on.
function asked(r?: ApprovalRequest): string {
  const named = (r?.approvers ?? []).filter((a) => a !== "administrators");
  return named.length > 0 ? `${named.join(", ")} or an administrator` : r ? "an administrator" : "approval";
}

// SentBy is the run that sent an approved plan, how it went and how long it
// took.
function SentBy({ result, scriptId, onNavigate }: { result: PlanResult; scriptId: string; onNavigate: Navigate }) {
  const { data: run } = useScriptRun(scriptId, result.run_id);
  return (
    <>
      Run <RunLink scriptId={scriptId} runId={result.run_id} onNavigate={onNavigate} /> sent {resultWords(result)}
      {run && run.duration_ms > 0 ? ` in ${formatDuration(run.duration_ms)}` : ""} {run && <StatusBadge run={run} />}
    </>
  );
}
