import { useState } from "react";
import { useDecideApproval, type ApprovalRequest } from "@/api/portal/hooks/approvals";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useAuthStore } from "@/stores/auth";

// Deciding a request (#2437, #2494): who is offered the controls, approving
// or declining one, and taking back one a run of the reader's own waits on
// (#2438, #2439).

/** useDecisions is what the reader may do with a request: decide it, or
 * withdraw it when they asked for it and may not decide it themselves. */
export function useDecisions(r: ApprovalRequest, isAdmin: boolean): { decides: boolean; withdraws: boolean } {
  const me = useAuthStore((s) => s.user);
  const email = me?.email ?? "";
  if (r.status !== "pending") return { decides: false, withdraws: false };
  const decides = mayDecide(r, isAdmin, email, me?.persona ?? "");
  return { decides, withdraws: !decides && mayWithdraw(r, email) };
}

// mayDecide mirrors the server's rule, to show the controls only to someone
// it would not refuse: an administrator decides any request; a held call's, a
// plan's and a file version's is also decided by a person or persona it names,
// never by its requester, or by one whose own automation needs the version,
// unless an administrator.
export function mayDecide(r: ApprovalRequest, isAdmin: boolean, email: string, persona: string): boolean {
  if (isAdmin) return true;
  if (r.subject_kind !== "call" && !runWaits(r)) return false;
  const mine = email.toLowerCase();
  const asked = [r.requester_email, ...(r.file?.needed_by ?? []).map((n) => n.owner)];
  if (mine && asked.some((a) => a.toLowerCase() === mine)) return false;
  return (r.approvers ?? []).some((a) => (mine && a.toLowerCase() === mine) || (persona !== "" && a === persona));
}

/** runWaits reports whether a run stopped to wait on the request, and goes on once it is approved. */
function runWaits(r: ApprovalRequest): boolean {
  return r.subject_kind === "plan" || r.subject_kind === "file_version";
}

// mayWithdraw is a request a run of the reader's own waits on, and nobody
// else's does.
function mayWithdraw(r: ApprovalRequest, email: string): boolean {
  const mine = (owner: string) => owner.toLowerCase() === email.toLowerCase();
  if (!runWaits(r) || email === "" || !mine(r.requester_email)) return false;
  return (r.file?.needed_by ?? []).every((n) => n.waiting === 0 || mine(n.owner));
}

/** Withdraw takes back a request the reader's own run waits on: a plan is not
 * sent, and a file version is not read. */
export function Withdraw({ request: r }: { request: ApprovalRequest }) {
  const decide = useDecideApproval();
  return (
    <div className="space-y-2 border-t pt-2">
      <Button
        size="sm"
        variant="outline"
        disabled={decide.isPending}
        onClick={() => decide.mutate({ id: r.id, decision: "withdraw", comment: "" })}
      >
        Withdraw request
      </Button>
      {decide.error && (
        <Alert variant="destructive">
          <AlertDescription>{decide.error.message}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

/** Decide approves or denies a request; approving a held call grants calls
 * until a deadline, at most what was asked. */
export function Decide({ request: r }: { request: ApprovalRequest }) {
  const id = r.id;
  const decide = useDecideApproval();
  const [comment, setComment] = useState("");
  const isCall = r.subject_kind === "call";
  const waits = runWaits(r);
  const [calls, setCalls] = useState(String(r.calls_asked ?? 1));
  const [until, setUntil] = useState("");
  const send = (decision: "approve" | "deny") =>
    decide.mutate({
      id,
      decision,
      comment: comment.trim(),
      ...(isCall && decision === "approve"
        ? { calls: Number(calls) || undefined, until: until ? new Date(until).toISOString() : undefined }
        : {}),
    });
  return (
    <div className="space-y-2 border-t pt-2">
      {isCall && (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <Label htmlFor={`calls-${id}`}>Approve</Label>
          <Input
            id={`calls-${id}`}
            type="number"
            min={1}
            max={r.calls_asked ?? 1}
            className="h-8 w-20"
            value={calls}
            onChange={(e) => setCalls(e.target.value)}
          />
          <Label htmlFor={`until-${id}`}>calls until</Label>
          <Input
            id={`until-${id}`}
            type="datetime-local"
            className="h-8 w-56"
            value={until}
            onChange={(e) => setUntil(e.target.value)}
          />
          <span className="text-xs text-muted-foreground">You may approve fewer than asked. With no time, 24 hours from now.</span>
        </div>
      )}
      <Label htmlFor={`comment-${id}`} className="text-xs text-muted-foreground">
        {waits ? "Comment" : "Comment for the requester"}
      </Label>
      <Textarea id={`comment-${id}`} rows={2} value={comment} onChange={(e) => setComment(e.target.value)} />
      {waits && <p className="text-xs text-muted-foreground">Sent to {r.requester_email}.</p>}
      <div className="flex gap-2">
        <Button size="sm" disabled={decide.isPending} onClick={() => send("approve")}>
          Approve
        </Button>
        <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => send("deny")}>
          Decline
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">Your decision is recorded with your name.</p>
      {decide.error && (
        <Alert variant="destructive">
          <AlertDescription>{decide.error.message}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}
