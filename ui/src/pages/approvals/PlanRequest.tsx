import { useState, type ReactNode } from "react";
import { usePlanCall, type ApprovalPlan, type ApprovalRequest, type PlanCall, type PlanGroup, type PlanResult } from "@/api/portal/hooks/approvals";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatWhen } from "@/pages/scripts/runFormat";
import { StatusBadges, requestPath } from "./ApprovalViews";
import { countOf, planTotals, resultWords } from "./planWords";

// A planned run's request (#2438): what an automation would send, for the
// people its policies name. A pending one shows every operation it would make
// and each recorded call; a decided one says who decided it and what came of
// it, since the recorded calls are deleted when a request ends.

type Navigate = (path: string) => void;

export function PlanRequest({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: Navigate }) {
  const plan = r.plan;
  if (r.status !== "pending" || !plan) return <DecidedPlan request={r} onNavigate={onNavigate} />;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="info">Plan</Badge>
        <PlanTitle request={r} onNavigate={onNavigate} />
        <StatusBadges request={r} />
      </div>
      <PlanFacts request={r} onNavigate={onNavigate} />
      <div className="flex flex-wrap gap-2">
        <Total n={plan.calls} noun="call" />
        <Total n={plan.items} noun="item" />
      </div>
      <h3 className="pt-1 text-sm font-semibold">What will be sent</h3>
      <Groups groups={plan.groups} />
      {plan.kept && <Sample key={r.id} request={r} />}
      <p className="text-sm text-muted-foreground" data-testid="plan-rule">
        {planRule(plan, r.requester_email)}
      </p>
    </>
  );
}

// PlanTitle names the automation and where it sends.
function PlanTitle({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: Navigate }) {
  return (
    <span className="min-w-0 break-words font-medium">
      <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/automations/${r.script_id}`)}>
        {r.script_name || r.script_id}
      </button>
      {r.connection ? ` on ${r.connection}` : ""}
    </span>
  );
}

// RunLink opens a run of the automation the request is about.
function RunLink({ request: r, run, onNavigate }: { request: ApprovalRequest; run: string; onNavigate: Navigate }) {
  return (
    <button type="button" className="break-all text-primary hover:underline" onClick={() => onNavigate(`/automations/${r.script_id}/runs/${run}`)}>
      {run}
    </button>
  );
}

function PlanFacts({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: Navigate }) {
  const persona = r.requester_persona ? `, as ${r.requester_persona}` : "";
  const named = (r.approvers ?? []).filter((a) => a !== "administrators");
  return (
    <dl className="grid grid-cols-1 gap-x-3 gap-y-1 text-sm sm:grid-cols-[150px_minmax(0,1fr)]">
      <Fact term="Asked by">
        {r.requester_email}
        {persona}, {formatWhen(r.created_at)}
      </Fact>
      {(r.handlers ?? []).length > 0 && (
        <Fact term="Held by">
          {(r.handlers ?? []).map((h) => (
            <p key={h.id}>
              {h.script}
              {h.summary ? `: “${h.summary}”` : ""}
            </p>
          ))}
        </Fact>
      )}
      <Fact term="Who decides">{named.length > 0 ? `${named.join(", ")}, or an administrator` : "an administrator"}</Fact>
      {r.expires_at && <Fact term="Expires">{formatWhen(r.expires_at)}</Fact>}
      {r.run_id && (
        <Fact term="Run">
          <RunLink request={r} run={r.run_id} onNavigate={onNavigate} /> is waiting
        </Fact>
      )}
    </dl>
  );
}

function Fact({ term, children }: { term: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{term}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </>
  );
}

function Total({ n, noun }: { n: number; noun: string }) {
  return (
    <div className="min-w-28 rounded-md border px-3 py-2">
      <p className="text-xl font-semibold tabular-nums">{n.toLocaleString("en-US")}</p>
      <p className="text-xs text-muted-foreground">{n === 1 ? noun : `${noun}s`}</p>
    </div>
  );
}

// GROUP_WORDS say what an operation that is not a call to a connection is.
const GROUP_WORDS: Partial<Record<PlanGroup["kind"], string>> = {
  database: "A statement on the application's database",
  output: "A file",
  message: "A message",
  state: "What the automation remembers",
};

function Groups({ groups }: { groups: PlanGroup[] }) {
  return (
    <div className="max-w-full overflow-x-auto rounded-md border">
      <table className="w-full text-sm">
        <thead className="text-left text-xs text-muted-foreground">
          <tr>
            <th className="px-3 py-2 font-medium">Operation</th>
            <th className="px-3 py-2 font-medium">Connection</th>
            <th className="px-3 py-2 font-medium">Calls</th>
            <th className="px-3 py-2 font-medium">Items</th>
          </tr>
        </thead>
        <tbody>
          {groups.map((g) => (
            <tr key={`${g.kind} ${g.operation} ${g.connection ?? ""}`} className="border-t align-top">
              <td className="px-3 py-2">
                <span className="break-words font-mono text-xs">{g.operation}</span>
                <p className="break-words text-xs text-muted-foreground">{g.route || GROUP_WORDS[g.kind] || ""}</p>
              </td>
              <td className="px-3 py-2">{g.connection}</td>
              <td className="px-3 py-2 tabular-nums">{g.calls.toLocaleString("en-US")}</td>
              <td className="px-3 py-2 tabular-nums">{g.items.toLocaleString("en-US")}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// Sample is one recorded call at a time, as it will be sent. A long list in it
// is cut to its first few until the whole call is asked for.
function Sample({ request: r }: { request: ApprovalRequest }) {
  const [n, setN] = useState(1);
  const [whole, setWhole] = useState(false);
  const { data: call, error } = usePlanCall(r.id, n, true);
  const of = call?.of ?? 1;
  return (
    <div className="space-y-1" data-testid="plan-sample">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm">
          <span className="font-semibold">Sample</span>{" "}
          {call && (
            <span className="text-xs text-muted-foreground">
              call {call.number} of {call.of} to {call.operation}
            </span>
          )}
        </p>
        {of > 1 && (
          <select
            aria-label="Recorded call"
            className="h-8 rounded-md border bg-background px-2 text-sm"
            value={n}
            onChange={(e) => {
              setN(Number(e.target.value));
              setWhole(false);
            }}
          >
            {Array.from({ length: of }, (_, i) => (
              <option key={i} value={i + 1}>
                Call {i + 1}
              </option>
            ))}
          </select>
        )}
      </div>
      {error && <p className="text-xs text-muted-foreground">This call can&apos;t be shown.</p>}
      {call && <CallText call={call} whole={whole} onWhole={setWhole} />}
    </div>
  );
}

// CallText is what one recorded call sends.
function CallText({ call, whole, onWhole }: { call: PlanCall; whole: boolean; onWhole: (whole: boolean) => void }) {
  const short = shortened(call.arguments);
  return (
    <>
      <pre className="max-h-80 max-w-full overflow-auto whitespace-pre-wrap break-words rounded border p-2 font-mono text-xs">
        {whole ? call.arguments : short}
      </pre>
      {short !== call.arguments && (
        <Button variant="link" size="sm" className="h-auto px-0" onClick={() => onWhole(!whole)}>
          {whole ? "Show less" : "Show the whole call"}
        </Button>
      )}
      {call.truncated && <p className="text-xs text-muted-foreground">The call is longer than can be shown here.</p>}
    </>
  );
}

const SHOWN_OF_A_LIST = 2;

// shortened is a call's JSON with each long list cut to its first two, and
// how many more there are. Text that is not JSON is shown as it is.
export function shortened(text: string): string {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return text;
  }
  const cuts: number[] = [];
  const cut = (v: unknown): unknown => {
    if (Array.isArray(v)) {
      if (v.length <= SHOWN_OF_A_LIST + 1) return v.map(cut);
      cuts.push(v.length - SHOWN_OF_A_LIST);
      return [...v.slice(0, SHOWN_OF_A_LIST).map(cut), `\u0000${cuts.length - 1}`];
    }
    if (v && typeof v === "object") return Object.fromEntries(Object.entries(v).map(([k, e]) => [k, cut(e)]));
    return v;
  };
  const short = cut(value);
  if (cuts.length === 0) return text;
  return JSON.stringify(short, null, 2).replace(/"\\u0000(\d+)"/g, (_, i: string) => `… ${(cuts[Number(i)] ?? 0).toLocaleString("en-US")} more`);
}

// planRule says what approving does, and what it cannot do.
function planRule(plan: ApprovalPlan, requester: string): string {
  if (plan.mode === "exact") {
    return `These calls were recorded and cannot be changed. Approving sends exactly these, in this order, as ${requester}.`;
  }
  const limit = `${countOf(plan.max_calls ?? plan.calls, "call")} and ${countOf(plan.max_items ?? plan.items, "item")}`;
  if (!plan.kept) {
    const why = plan.not_kept ?? "What it would send is not kept";
    return `${why.charAt(0).toUpperCase()}${why.slice(1)}, so there is no sample. Approving runs the automation again, up to ${limit}.`;
  }
  return `This automation needs its calls' answers, so approving runs it again. It may send up to ${limit}. Past that it stops and asks again.`;
}

// DecidedPlan is a plan nobody has left to decide: what it asked for, who
// answered, and what was sent.
function DecidedPlan({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: Navigate }) {
  return (
    <div className="space-y-1" data-testid="plan-decided">
      <div className="flex flex-wrap items-center gap-2">
        <StatusBadges request={r} />
        <PlanTitle request={r} onNavigate={onNavigate} />
        <span className="ml-auto text-xs text-muted-foreground">{r.plan ? planTotals(r.plan) : ""}</span>
      </div>
      <PlanOutcome request={r} onNavigate={onNavigate} />
    </div>
  );
}

function PlanOutcome({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: Navigate }) {
  const by = `By ${r.decided_by}, ${formatWhen(r.decided_at)}`;
  switch (r.status) {
    case "expired":
      return <Said>Nobody decided it in time. Nothing was sent.</Said>;
    case "withdrawn":
      return (
        <Said>
          {r.decided_by || r.requester_email} withdrew this request{r.decision_comment ? `: “${r.decision_comment}”` : "."} Nothing was sent.
        </Said>
      );
    case "denied":
      return (
        <Said>
          {by}
          {r.decision_comment ? `: “${r.decision_comment}”` : "."} Nothing was sent.
        </Said>
      );
  }
  const result = r.plan?.result;
  if (!result) return <Said>{by}. It is being sent.</Said>;
  return <Sent request={r} result={result} by={by} onNavigate={onNavigate} />;
}

function Said({ children }: { children: ReactNode }) {
  return <p className="break-words text-sm text-muted-foreground">{children}</p>;
}

// Sent is what the run that sent an approved plan did: all of it, part of it
// and why it stopped, or up to its limit and what it asked for next.
function Sent({ request: r, result, by, onNavigate }: { request: ApprovalRequest; result: PlanResult; by: string; onNavigate: Navigate }) {
  const run = <RunLink request={r} run={result.run_id} onNavigate={onNavigate} />;
  if (result.next_request_id) {
    const next = result.next_request_id;
    return (
      <Note tone="amber" title={`Stopped at ${countOf(result.sent, "call")}`}>
        Run {run} reached what was approved and asked again for the rest:{" "}
        <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(requestPath(next))}>
          open that request
        </button>
        .
      </Note>
    );
  }
  if (result.error) {
    return (
      <Note tone="red" title={`${resultWords(result)} ${result.of === 1 ? "was" : "were"} sent`}>
        Run {run} stopped: {result.error.replace(/\.?$/, ".")} Nothing is sent again on its own.
      </Note>
    );
  }
  return (
    <Said>
      {by}. Run {run} sent {resultWords(result)}.
    </Said>
  );
}

const TONES = {
  red: "border-red-500/50 bg-red-500/5 text-red-700 dark:text-red-300",
  amber: "border-amber-500/50 bg-amber-500/5 text-amber-700 dark:text-amber-300",
};

function Note({ tone, title, children }: { tone: keyof typeof TONES; title: string; children: ReactNode }) {
  return (
    <div className={`rounded-md border p-3 text-sm ${TONES[tone]}`}>
      <p className="font-medium">{title}</p>
      <p className="whitespace-pre-line break-words">{children}</p>
    </div>
  );
}
