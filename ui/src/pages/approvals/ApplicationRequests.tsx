import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { Badge } from "@/components/ui/badge";
import { formatWhen } from "@/pages/scripts/runFormat";
import { FromAgent, StatusBadges } from "./ApprovalViews";

// ApplicationAccessRequest opens a site environment to everyone its
// application environment's identity provider signs in (#2878).
export function ApplicationAccessRequest({ request: r }: { request: ApprovalRequest }) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{r.site_name}</span>
        <span className="text-sm text-muted-foreground">{r.target}</span>
        <Badge variant="warning">Application sign-in</Badge>
        <FromAgent request={r} />
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Open environment {r.target} of site {r.site_name} to everyone {r.application_name}'s identity provider signs in, with no platform account.
        Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      <dl className="grid grid-cols-[6rem_1fr] gap-y-1 text-sm">
        <dt className="text-muted-foreground">Provider</dt>
        <dd className="break-all">{r.rendering}</dd>
        <dt className="text-muted-foreground">Today</dt>
        <dd>People with platform access</dd>
        <dt className="text-muted-foreground">After</dt>
        <dd>Anyone the provider signs in, with no platform account</dd>
      </dl>
    </>
  );
}

// ApplicationIdentityRequest names or changes an application environment's
// identity provider (#2878): who signs people in to it.
export function ApplicationIdentityRequest({ request: r }: { request: ApprovalRequest }) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{r.application_name}</span>
        <span className="text-sm text-muted-foreground">{r.target}</span>
        <Badge variant="warning">Identity provider</Badge>
        <FromAgent request={r} />
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Sign people in to environment {r.target} of application {r.application_name} through {r.rendering}. Asked by {r.requester_email}{" "}
        {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
    </>
  );
}

// RenameRequest renames an application, or an automation that is a part of a
// released application, that an agent asked to rename (#2875). rendering is
// the name it had when asked and target the name asked for; approving lets the
// agent's next call rename it.
export function RenameRequest({ request: r }: { request: ApprovalRequest }) {
  const app = r.purpose === "application_rename";
  const from = r.rendering ?? (app ? r.application_name : r.script_name) ?? "";
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{from}</span>
        <Badge variant="warning">Rename</Badge>
        <FromAgent request={r} />
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Rename {app ? "application" : "automation"} {from} to {r.target}
        {app ? "" : ", a part of a released application"}. Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      <p className="text-xs text-muted-foreground">
        Approving lets the agent&apos;s next call rename it. Its owner can also rename it on its page.
      </p>
    </>
  );
}

// ReleaseMoveRequest is an agent's release, promote or rollback into an
// application environment only people release into (#2968). rendering is the
// question the person would have been asked in their client; approving lets
// the agent's next call make exactly that move.
export function ReleaseMoveRequest({ request: r }: { request: ApprovalRequest }) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{r.application_name}</span>
        <span className="text-sm text-muted-foreground">{r.target}</span>
        <Badge variant="warning">Release</Badge>
        <FromAgent request={r} />
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        {r.rendering?.replace(/ Accept to do it now\.$/, "")} Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      <p className="text-xs text-muted-foreground">
        Approving lets the agent&apos;s next call make this one move. If anything is released or promoted first, the agent has to
        ask again.
      </p>
    </>
  );
}
