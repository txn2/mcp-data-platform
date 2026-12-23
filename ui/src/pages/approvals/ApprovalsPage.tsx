import { useSite, useSiteCompare, type Site } from "@/api/portal/hooks/sites";
import { useEffect, useState } from "react";
import {
  useApproval,
  useApprovalPage,
  useRecentCalls,
  type ApprovalKind,
  type ApprovalRequest,
  type ApprovalStatus,
  type RecentCall,
} from "@/api/portal/hooks/approvals";
import { Pager } from "@/components/patterns/Pager";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { useAuthStore } from "@/stores/auth";
import { PreviewButton } from "@/pages/scripts/endpoints/FormPublish";
import { formatWhen } from "@/pages/scripts/runFormat";
import {
  APPROVAL_STATUS_LABEL,
  AllRequestsLink,
  DecidedNote,
  FromAgent,
  NothingPending,
  StatusBadges,
  fromAgent,
} from "./ApprovalViews";
import { APPROVAL_KINDS } from "./approvalKinds";
import { ApplicationAccessRequest, ApplicationIdentityRequest, ReleaseMoveRequest, RenameRequest } from "./ApplicationRequests";
import { SiteFolderRequest } from "./SiteFolderRequest";
import { FileRequest } from "./FileRequest";
import { PlanRequest } from "./PlanRequest";
import { Decide, Withdraw, useDecisions } from "./DecideRequest";

// ApprovalsPage is the Approvals queue (#2437, #2494). An administrator reads
// every request and decides the pending ones, their own included; anyone else
// reads their own and the held calls whose policies name them, and decides
// those. A request names a version of a form to be served to people who are
// not signed in, a version of a script to run as a tool-call handler, a site
// release, or a call a policy held, with the platform's reading of it and the
// requester's recent calls of the same operation.

// A denied request reads Declined (#2907); the value sent stays "denied".
const FILTERS: { value: ApprovalStatus | ""; label: string }[] = [
  { value: "", label: "All" },
  { value: "pending", label: APPROVAL_STATUS_LABEL.pending },
  { value: "approved", label: APPROVAL_STATUS_LABEL.approved },
  { value: "denied", label: APPROVAL_STATUS_LABEL.denied },
  { value: "withdrawn", label: APPROVAL_STATUS_LABEL.withdrawn },
  { value: "expired", label: APPROVAL_STATUS_LABEL.expired },
];

const PER_PAGE = 25;

export function ApprovalsPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  // An email sent before #2907 links to /approvals?request=<id>.
  const requestId = new URLSearchParams(window.location.search).get("request") ?? "";
  if (requestId) return <ApprovalOpenPage id={requestId} onNavigate={onNavigate} />;
  return <RequestList isAdmin={isAdmin} onNavigate={onNavigate} />;
}

/**
 * ApprovalOpenPage is one request at /approvals/<id> (#2725, #2907), the page
 * an approval email and the Inbox open, whatever the reader's areas: pending
 * with its decision controls for someone it names, or decided with who
 * decided it and nothing left to do. A request the reader may not read
 * answers as one that does not exist.
 */
export function ApprovalOpenPage({ id, onNavigate }: { id: string; onNavigate: (path: string) => void }) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const { data, isLoading, error } = useApproval(id);
  return (
    <div className="space-y-4">
      <AllRequestsLink onNavigate={onNavigate} />
      {isLoading && <p className="text-sm text-muted-foreground">Loading...</p>}
      {error && (
        <div className="max-w-xl space-y-2 rounded-md border p-4" data-testid="approval-unavailable">
          <p className="font-medium">This request can&apos;t be shown.</p>
          <p className="text-sm text-muted-foreground">It may have been removed, or it is for someone else to decide.</p>
          <Button size="sm" variant="outline" onClick={() => onNavigate("/feedback#waiting")}>
            Open your Inbox
          </Button>
        </div>
      )}
      {data && <RequestCard request={data} isAdmin={isAdmin} onNavigate={onNavigate} standalone />}
    </div>
  );
}

/** isNothingPending is the unfiltered Pending list read empty (#2725). */
function isNothingPending(status: string, kind: string, data?: ApprovalRequest[]): boolean {
  return status === "pending" && kind === "" && data?.length === 0;
}

/** Choice is one filter of the list: its label and a select. */
function Choice({ id, label, value, options, onChange }: {
  id: string;
  label: string;
  value: string;
  options: { value: string; label: string }[];
  onChange: (value: string) => void;
}) {
  return (
    <>
      <Label htmlFor={id} className="text-xs text-muted-foreground">
        {label}
      </Label>
      <select id={id} className="h-8 rounded-md border bg-background px-2 text-sm" value={value} onChange={(e) => onChange(e.target.value)}>
        {options.map((o) => (
          <option key={o.label} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </>
  );
}

/** useRequestPage is one page of the requests a status and a type keep (#3556). */
function useRequestPage(status: ApprovalStatus | "", kind: ApprovalKind | "") {
  const [page, setPage] = useState(1);
  const { data, isLoading, error } = useApprovalPage({ status, kind, page, perPage: PER_PAGE });
  const total = data?.total ?? 0;
  // Deciding the last request of the last page leaves that page empty: the
  // list goes to the page that is last now.
  const last = Math.max(1, Math.ceil(total / PER_PAGE));
  useEffect(() => {
    if (data && page > last) setPage(last);
  }, [data, page, last]);
  return { requests: data?.requests, total, page, setPage, isLoading, error };
}

function RequestList({ isAdmin, onNavigate }: { isAdmin: boolean; onNavigate: (path: string) => void }) {
  const [status, setStatus] = useState<ApprovalStatus | "">("pending");
  const [kind, setKind] = useState<ApprovalKind | "">("");
  const { requests, total, page, setPage, isLoading, error } = useRequestPage(status, kind);
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Choice
          id="approval-status"
          label="Status"
          value={status}
          options={FILTERS}
          onChange={(v) => {
            setStatus(v as ApprovalStatus | "");
            setPage(1);
          }}
        />
        <Choice
          id="approval-kind"
          label="Type"
          value={kind}
          options={APPROVAL_KINDS}
          onChange={(v) => {
            setKind(v as ApprovalKind | "");
            setPage(1);
          }}
        />
        {total > 0 && (
          <span className="ml-auto text-sm tabular-nums text-muted-foreground" data-testid="approvals-total">
            {total.toLocaleString()} {total === 1 ? "request" : "requests"}
          </span>
        )}
      </div>
      {isLoading && <p className="text-sm text-muted-foreground">Loading...</p>}
      {error && (
        <Alert variant="destructive">
          <AlertDescription>The requests could not be read.</AlertDescription>
        </Alert>
      )}
      {requests && total === 0 && <NoRequests waiting={isNothingPending(status, kind, requests)} onNavigate={onNavigate} />}
      <ul className="space-y-3">
        {(requests ?? []).map((r) => (
          <li key={r.id}>
            <RequestCard request={r} isAdmin={isAdmin} onNavigate={onNavigate} />
          </li>
        ))}
      </ul>
      {total > PER_PAGE && <Pager page={page} perPage={PER_PAGE} total={total} onPage={setPage} />}
    </div>
  );
}

/** NoRequests is a list nothing matches: with nothing waiting, what was decided recently. */
function NoRequests({ waiting, onNavigate }: { waiting: boolean; onNavigate: (path: string) => void }) {
  if (waiting) return <NothingPending onNavigate={onNavigate} />;
  return <p className="text-sm text-muted-foreground">No requests.</p>;
}

/** StatusBadges are the request's status and whether its asker approved it. */
/** ScriptRequest is what a form's approval shows: the form, its changes and a preview. */
function ScriptRequest({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: (path: string) => void }) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className="font-medium underline" onClick={() => onNavigate(`/automations/${r.script_id}`)}>
          {r.script_name || r.script_id}
        </button>
        <span className="text-sm text-muted-foreground">version {r.version}</span>
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Serve this form to people who are not signed in. Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      <Changes request={r} />
      <div className="flex flex-wrap items-center gap-2">
        <PreviewButton scriptId={r.script_id} version={r.version} label={`Preview version ${r.version}`} />
      </div>
    </>
  );
}

/** SiteRequest is what a site release's approval shows. */
function SiteRequest({ request: r }: { request: ApprovalRequest }) {
  if (r.purpose === "site_public") return <SitePublicRequest request={r} />;
  if (r.purpose === "site_redirect") return <SiteRedirectRequest request={r} />;
  if (r.purpose === "site_folder") return <SiteFolderRequest request={r} />;
  if (r.purpose === "site_application") return <ApplicationAccessRequest request={r} />;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{r.site_name}</span>
        <span className="text-sm text-muted-foreground">release {r.version}</span>
        <FromAgent request={r} />
        <StatusBadges request={r} />
      </div>
      <AgentNote request={r} />
      <p className="text-sm">
        Serve this release in {r.target}. Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      {r.site_name && <SiteRequestChanges site={r.site_name} target={r.target ?? ""} release={r.version} />}
    </>
  );
}

function AgentNote({ request: r }: { request: ApprovalRequest }) {
  if (!fromAgent(r) || r.status !== "pending") return null;
  return <p className="text-xs text-muted-foreground">The agent's session can't decide this; a person decides here. Look at the release on the site first.</p>;
}

/** The target and path rule a redirect request was asked for, from its stamp. */
function redirectAsked(stamp: string): { target: string; keepPath: boolean } {
  const m = /^redirect:(true|false):(.*)$/.exec(stamp);
  return m ? { target: m[2] ?? "", keepPath: m[1] === "true" } : { target: "", keepPath: false };
}

// SiteRedirectRequest is a request to send every visitor of an environment that
// requires approval to another website (#2632), naming the target.
function SiteRedirectRequest({ request: r }: { request: ApprovalRequest }) {
  const asked = redirectAsked(r.source_sha256 ?? "");
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{r.site_name}</span>
        <span className="text-sm text-muted-foreground">{r.target}</span>
        <Badge variant="warning">Redirect</Badge>
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Send every visitor of {r.target} to another website. Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      <div className="space-y-0.5">
        <p className="text-xs font-medium text-muted-foreground">Target</p>
        <p className="break-all font-mono text-sm">{asked.target}</p>
        <p className="text-xs text-muted-foreground">{asked.keepPath ? "The path and query are kept." : "Every path goes to this address as written."}</p>
      </div>
    </>
  );
}

// SitePublicRequest is a request to open a private site environment to anyone
// (#2604): it names every address that would stop asking for a sign-in.
function SitePublicRequest({ request: r }: { request: ApprovalRequest }) {
  const data = useSite(r.site_name ?? "").data;
  const target = r.target ?? "";
  const env = data?.environments.find((e) => e.name === target);
  const hosts = publicHosts(data, target);
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{r.site_name}</span>
        <span className="text-sm text-muted-foreground">{target}</span>
        <Badge variant="info">Make public</Badge>
        <FromAgent request={r} />
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Open {target} to anyone, without a sign-in. Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      {hosts.length > 0 && (
        <div className="space-y-0.5">
          <p className="text-xs font-medium text-muted-foreground">Becomes public</p>
          {hosts.map((h) => (
            <p key={h} className="break-all font-mono text-sm">
              {h.replace(/^https?:\/\//, "")}
            </p>
          ))}
        </div>
      )}
      {(env?.release ?? 0) > 0 && <p className="text-xs text-muted-foreground">{target} serves release {env?.release} today. Its shares stop mattering while it is public.</p>}
    </>
  );
}

/** Every address of a site environment: its pages address and its domains. */
function publicHosts(site: Site | undefined, env: string): string[] {
  if (!site) return [];
  const own = site.pages_addresses?.[env] ?? "";
  return [own, ...site.domains.filter((d) => d.environment === env).map((d) => d.hostname)].filter(Boolean);
}

// SiteRequestChanges is what approving would change on the environment (#2559),
// read from the two releases' file digests.
function SiteRequestChanges({ site, target, release }: { site: string; target: string; release: number }) {
  const data = useSite(site).data;
  const from = data?.environments.find((e) => e.name === target)?.release ?? 0;
  const cmp = useSiteCompare(site, from, data ? release : 0).data;
  if (!cmp) return null;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Badge variant="info">{cmp.changed.length} files changed</Badge>
      <Badge variant="success">{cmp.added.length} added</Badge>
      <Badge variant="danger">{cmp.removed.length} removed</Badge>
      <Badge variant="muted">{cmp.redirects_added.length} redirects added</Badge>
    </div>
  );
}

function RequestCard({
  request: r,
  isAdmin,
  onNavigate,
  standalone = false,
}: {
  request: ApprovalRequest;
  isAdmin: boolean;
  onNavigate: (path: string) => void;
  /** The request on its own page, from its email: a decided one says who decided it (#2725). */
  standalone?: boolean;
}) {
  const { decides, withdraws } = useDecisions(r, isAdmin);
  return (
    <div className="space-y-2 rounded-md border p-3" data-testid={`approval-${r.id}`}>
      <RequestBody request={r} onNavigate={onNavigate} decides={decides} />
      <Decided request={r} standalone={standalone} />
      {decides && <Decide request={r} />}
      {withdraws && <Withdraw request={r} />}
    </div>
  );
}

// Decided is how a decided request says who decided it: on its own page, the
// note with nothing left to do (#2725); in the list, one line.
function Decided({ request: r, standalone }: { request: ApprovalRequest; standalone: boolean }) {
  // A plan's own body says who decided it and what was sent (#2438).
  if (r.subject_kind === "plan") return null;
  if (standalone) return r.status === "pending" ? null : <DecidedNote request={r} />;
  if (!r.decided_by) return null;
  return (
        <p className="text-xs text-muted-foreground">
          {APPROVAL_STATUS_LABEL[r.status]} by {r.decided_by} {r.decided_at ? formatWhen(r.decided_at) : ""}
          {r.decision_comment ? `: ${r.decision_comment}` : ""}
        </p>
  );
}

function RequestBody({ request: r, onNavigate, decides }: { request: ApprovalRequest; onNavigate: (path: string) => void; decides: boolean }) {
  switch (r.subject_kind) {
    case "call":
      return <CallRequest request={r} decides={decides} />;
    case "plan":
      return <PlanRequest request={r} onNavigate={onNavigate} />;
    case "file_version":
      return <FileRequest request={r} onNavigate={onNavigate} />;
    case "site_release":
    case "site_environment":
      return <SiteRequest request={r} />;
  }
  return <PurposeRequest request={r} onNavigate={onNavigate} />;
}

// PurposeRequest is a request about an application or a script, by what it asks.
function PurposeRequest({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: (path: string) => void }) {
  if (r.purpose === "call_handler") return <HandlerVersionRequest request={r} onNavigate={onNavigate} />;
  if (r.purpose === "application_release") return <ReleaseMoveRequest request={r} />;
  if (r.subject_kind === "application_environment") return <ApplicationIdentityRequest request={r} />;
  if (r.purpose === "application_rename" || r.purpose === "script_rename") return <RenameRequest request={r} />;
  return <ScriptRequest request={r} onNavigate={onNavigate} />;
}

// whoDecides names who may decide a held call's request.
function whoDecides(r: ApprovalRequest): string {
  const named = (r.approvers ?? []).filter((a) => a !== "administrators");
  return named.length > 0 ? `${named.join(", ")}, or an administrator` : "an administrator";
}

const RECENT_OUTCOME: Record<RecentCall["outcome"], string> = {
  ran: "Ran",
  ran_on_allowance: "Ran on an allowance",
  failed: "Failed",
  held: "Held",
  refused: "Refused",
};

// CallRequest is a call a policy held (#2437): what the platform read of it,
// which policies held it and what they said, who decides, and the requester's
// recent calls of the operation.
function CallRequest({ request: r, decides }: { request: ApprovalRequest; decides: boolean }) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="info">Call</Badge>
        <span className="font-medium">
          {r.operation || r.tool} on {r.connection}
        </span>
        <StatusBadges request={r} />
      </div>
      <CallFacts request={r} />
      {r.rendering && (
        <div className="space-y-1">
          <p className="text-sm font-medium">The call, as the platform read it</p>
          <pre className="max-w-full overflow-x-auto whitespace-pre-wrap break-words rounded border p-2 font-mono text-xs">{r.rendering}</pre>
          <p className="text-xs text-muted-foreground">
            Frozen when it was filed, and cannot be changed. Approving lets {r.requester_email} make that many more {r.operation || r.tool} calls
            on {r.connection} until the time set; past it, or once they are used, the policy decides again.
          </p>
        </div>
      )}
      <Allowance request={r} />
      <RecentCalls request={r} enabled={decides || r.status === "pending"} />
    </>
  );
}

// CallFacts are who asked, for what, why, what held the call and who decides.
function CallFacts({ request: r }: { request: ApprovalRequest }) {
  const persona = r.requester_persona ? `, as ${r.requester_persona}` : "";
  const held = r.handlers ?? [];
  return (
    <dl className="grid grid-cols-1 gap-x-3 gap-y-1 text-sm sm:grid-cols-[150px_minmax(0,1fr)]">
      <dt className="text-muted-foreground">Asked by</dt>
      <dd className="min-w-0 break-words">
        {r.requester_email}
        {persona}, {formatWhen(r.created_at)}
      </dd>
      <dt className="text-muted-foreground">Asks for</dt>
      <dd>{plural(r.calls_asked ?? 1, "call")}</dd>
      {r.reason && (
        <>
          <dt className="text-muted-foreground">Reason</dt>
          <dd className="min-w-0 break-words">“{r.reason}”</dd>
        </>
      )}
      {held.length > 0 && (
        <>
          <dt className="text-muted-foreground">Held by</dt>
          <dd className="min-w-0 space-y-0.5 break-words">
            {held.map((h) => (
              <p key={h.id}>
                {h.script}
                {h.summary ? `: “${h.summary}”` : ""}
              </p>
            ))}
          </dd>
        </>
      )}
      <dt className="text-muted-foreground">Who decides</dt>
      <dd>{whoDecides(r)}</dd>
    </dl>
  );
}

// Allowance is what an approved call request grants and how much of it is used.
function Allowance({ request: r }: { request: ApprovalRequest }) {
  if (r.status !== "approved" || !r.calls_approved) return null;
  const used = r.calls_used ?? 0;
  const spent = used >= r.calls_approved;
  return (
    <p className="text-sm" data-testid="allowance">
      {spent
        ? `${used} of ${r.calls_approved} used. The next call is held again by its policy.`
        : `${plural(r.calls_approved, "call")}${r.until ? ` until ${formatWhen(r.until)}` : ""}. ${used} used. Make the call again to use it.`}
    </p>
  );
}

// RecentCalls is the requester's calls of the operation in the last day.
function RecentCalls({ request: r, enabled }: { request: ApprovalRequest; enabled: boolean }) {
  const { data } = useRecentCalls(r.id, enabled);
  if (!data || data.length === 0) return null;
  return (
    <div className="space-y-1" data-testid="recent-calls">
      <p className="text-sm font-medium">
        {r.requester_email}&apos;s calls on {r.operation || r.tool}, last 24 hours
      </p>
      <div className="max-w-full overflow-x-auto">
        <table className="w-full text-xs">
          <thead className="text-muted-foreground">
            <tr>
              <th className="py-1 pr-2 text-left font-normal">Time</th>
              <th className="py-1 pr-2 text-left font-normal">Items</th>
              <th className="py-1 text-left font-normal">Outcome</th>
            </tr>
          </thead>
          <tbody>
            {data.map((c, i) => (
              <tr key={`${c.at}-${i}`} className="border-t">
                <td className="py-1 pr-2">{formatWhen(c.at)}</td>
                <td className="py-1 pr-2">{c.items || "-"}</td>
                <td className="py-1">{RECENT_OUTCOME[c.outcome] ?? c.outcome}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// HandlerVersionRequest is a version of a script waiting to run as a
// tool-call handler (#2436): administrators decide it, and an approved
// version runs with the roles of the administrator who approved it.
function HandlerVersionRequest({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: (path: string) => void }) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="info">Handler version</Badge>
        <button type="button" className="font-medium underline" onClick={() => onNavigate(`/automations/${r.script_id}`)}>
          {r.script_name || r.script_id}
        </button>
        <span className="text-sm text-muted-foreground">version {r.version}</span>
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Saved by {r.requester_email} {formatWhen(r.created_at)}. If approved, it runs as this script&apos;s policies, transforms
        and watches with your roles, in place of the version approved before.
      </p>
      <Changes request={r} />
    </>
  );
}

function plural(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? "" : "s"}`;
}

function Changes({ request: r }: { request: ApprovalRequest }) {
  const c = r.changes;
  if (!c.approved_version) {
    return <p className="text-xs text-muted-foreground">No version of this form was approved before.</p>;
  }
  return (
    <details className="text-xs">
      <summary className="cursor-pointer text-muted-foreground">
        Changed since version {c.approved_version} (approved): {c.added} lines added, {c.removed} removed
      </summary>
      {c.diff ? (
        <pre className="mt-2 max-h-80 overflow-auto rounded bg-muted p-2 font-mono text-xs">{c.diff}</pre>
      ) : (
        <p className="mt-1 text-muted-foreground">The approved version is no longer kept, so no comparison is shown.</p>
      )}
      {c.truncated && <p className="mt-1 text-muted-foreground">The comparison is cut short here.</p>}
    </details>
  );
}
