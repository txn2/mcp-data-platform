import { useState, type ReactNode } from "react";
import { apiFetch } from "@/api/portal/client";
import { useDecideApproval, type ApprovalRequest } from "@/api/portal/hooks/approvals";
import { useDecideAccessRequest, type AccessRequest } from "@/api/portal/hooks/accessRequests";
import { useMarkNotificationsRead, type NotificationItem } from "@/api/portal/hooks/notifications";
import {
  useAppendThreadEvent,
  useRequestValidation,
  useRespondValidation,
  useUpdateThread,
} from "@/api/portal/hooks/threads";
import type { WaitingEntry } from "@/api/portal/hooks/waiting";
import type { ThreadStatus, ThreadWithMeta } from "@/api/portal/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { STATUS_LABEL } from "@/components/feedback/meta";
import { StatusMenu } from "@/components/feedback/thread/StatusMenu";
import { SignoffBadge, signoffTargetOf } from "@/components/feedback/SignoffBadge";
import { APPROVAL_STATUS_LABEL, fromAgent } from "@/pages/approvals/ApprovalViews";
import { formatWhen } from "@/pages/scripts/runFormat";
import { useAuthStore } from "@/stores/auth";
import { KIND_LABEL, aboutText, formatSince, portalPath, repliesText, toldText } from "./waitingText";

// The rows of the Inbox's Waiting on you list (#2907), one per kind, each
// acted on where it is listed. A row the reader acted on stays in the list,
// saying what happened, until they leave the tab or dismiss it; the next
// refresh drops it from the server's list.

/** Settled is what a row says once it was acted on. */
export interface Settled {
  text: string;
  /** other: someone else decided first, so the row offers Dismiss. */
  tone: "done" | "other";
  /** The status badge the settled row shows in place of its kind's. */
  status?: string;
}

export interface RowProps {
  entry: WaitingEntry;
  settled?: Settled;
  onSettle: (s: Settled) => void;
  onDismiss: () => void;
  onOpenThread: (id: string) => void;
  onNavigate: (path: string) => void;
}

/** errorText is the server's sentence for a refused action. */
function errorText(err: unknown): string {
  return err instanceof Error ? err.message : "Something went wrong.";
}

/** conflict reports a refusal because the request was already decided. */
function conflict(err: unknown): boolean {
  return typeof err === "object" && err !== null && (err as { status?: number }).status === 409;
}

/** A row: its kind, how long it has waited, its title, what it is about, and its actions. */
function RowShell({
  entry,
  badge,
  extra,
  detail,
  excerpt,
  settled,
  onDismiss,
  children,
}: {
  entry: WaitingEntry;
  badge?: string;
  /** More beside the kind, such as an item's sign-off. */
  extra?: ReactNode;
  detail?: ReactNode;
  excerpt?: string;
  settled?: Settled;
  onDismiss: () => void;
  children: ReactNode;
}) {
  const status = settled?.status ?? badge;
  return (
    <li className="space-y-1.5 border-b px-4 py-3 last:border-b-0" data-testid={`waiting-${entry.kind}-${entry.id}`}>
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span className="font-medium text-foreground">{KIND_LABEL[entry.kind]}</span>
        {status && <Badge variant="muted">{status}</Badge>}
        {extra}
        {!settled && <span>{formatSince(entry.since)}</span>}
      </div>
      <p className="text-sm font-medium">{entry.title}</p>
      {detail && <p className="text-sm text-muted-foreground">{detail}</p>}
      {excerpt && <p className="line-clamp-2 border-l-2 pl-2 text-sm text-muted-foreground">{excerpt}</p>}
      {settled ? (
        <div className="flex flex-wrap items-center gap-2 pt-1" role="status">
          <p className={settled.tone === "done" ? "text-sm text-emerald-700 dark:text-emerald-300" : "text-sm"}>{settled.text}</p>
          {settled.tone === "other" && (
            <Button size="xs" variant="ghost" onClick={onDismiss}>
              Dismiss
            </Button>
          )}
        </div>
      ) : (
        children
      )}
    </li>
  );
}

function Actions({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap items-center gap-2 pt-1">{children}</div>;
}

function Refusal({ text }: { text: string }) {
  return (
    <p role="alert" className="text-sm text-destructive">
      {text}
    </p>
  );
}

// --- Approval ---------------------------------------------------------------

/** namedOn reports whether the request names the reader as an approver. */
function namedOn(r: ApprovalRequest, email: string, persona: string): boolean {
  const me = email.toLowerCase();
  return (r.approvers ?? []).some((a) => (me !== "" && a.toLowerCase() === me) || (persona !== "" && a === persona));
}

export function ApprovalRow(p: RowProps) {
  const r = p.entry.record as ApprovalRequest;
  const me = useAuthStore((s) => s.user);
  const decide = useDecideApproval();
  const [declining, setDeclining] = useState(false);
  const [comment, setComment] = useState("");
  const asked = `${r.requester_email}${fromAgent(r) ? "'s agent" : ""} asked.`;
  const role = namedOn(r, me?.email ?? "", me?.persona ?? "")
    ? "You are named as an approver on this request."
    : "You decide it as an administrator.";
  const send = (decision: "approve" | "deny") =>
    decide.mutate(
      { id: r.id, decision, comment: decision === "deny" ? comment.trim() : "" },
      {
        onSuccess: () =>
          p.onSettle({
            tone: "done",
            status: decision === "approve" ? "Approved" : "Declined",
            text: `${decision === "approve" ? "Approved" : "Declined"}. ${r.requester_email} has been told.`,
          }),
        onError: (err) => {
          if (!conflict(err)) return;
          // Another approver decided while the list was open: say who.
          void apiFetch<ApprovalRequest>(`/approvals/${encodeURIComponent(r.id)}`)
            .then((now) =>
              p.onSettle({
                tone: "other",
                status: APPROVAL_STATUS_LABEL[now.status],
                text: `${APPROVAL_STATUS_LABEL[now.status]}${now.decided_by ? ` by ${now.decided_by}` : ""}${
                  now.decided_at ? ` on ${formatWhen(now.decided_at)}` : ""
                }. Nothing is left to do.`,
              }),
            )
            .catch(() => p.onSettle({ tone: "other", text: "Someone else decided this first. Nothing is left to do." }));
        },
      },
    );
  return (
    <RowShell entry={p.entry} detail={`${asked} ${role}`} settled={p.settled} onDismiss={p.onDismiss}>
      {declining ? (
        <div className="space-y-2 pt-1">
          <Label htmlFor={`decline-${r.id}`} className="text-xs text-muted-foreground">
            Comment for the requester (optional)
          </Label>
          <Textarea id={`decline-${r.id}`} rows={2} value={comment} onChange={(e) => setComment(e.target.value)} />
          <Actions>
            <Button size="xs" variant="destructive" disabled={decide.isPending} onClick={() => send("deny")}>
              Decline
            </Button>
            <Button size="xs" variant="ghost" onClick={() => setDeclining(false)}>
              Cancel
            </Button>
          </Actions>
        </div>
      ) : (
        <Actions>
          <Button size="xs" disabled={decide.isPending} onClick={() => send("approve")}>
            Approve
          </Button>
          <Button size="xs" variant="outline" disabled={decide.isPending} onClick={() => setDeclining(true)}>
            Decline
          </Button>
          <Button size="xs" variant="ghost" onClick={() => p.onNavigate(portalPath(p.entry.link))}>
            <span className="sm:hidden">Open</span>
            <span className="hidden sm:inline">Open request</span>
          </Button>
        </Actions>
      )}
      {decide.error && !conflict(decide.error) && <Refusal text={errorText(decide.error)} />}
    </RowShell>
  );
}

// --- Access request ---------------------------------------------------------

const ACCESS_TYPE_WORD: Record<string, string> = {
  asset: "An asset",
  collection: "A collection",
  prompt: "A prompt",
  resource: "A file",
};

export function AccessRequestRow(p: RowProps) {
  const r = p.entry.record as AccessRequest;
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const decide = useDecideAccessRequest();
  const name = r.target_name || p.entry.about?.title || "the item";
  const whose = r.owner_email.toLowerCase() === me ? "you own" : `owned by ${r.owner_email}`;
  const detail = `${ACCESS_TYPE_WORD[r.target_type] ?? "An item"} ${whose}.${r.message ? ` “${r.message}”` : ""}`;
  const send = (decision: "viewer" | "editor" | "decline") =>
    decide.mutate(
      { id: r.id, decision },
      {
        onSuccess: () =>
          p.onSettle(
            decision === "decline"
              ? { tone: "done", status: "Declined", text: `Declined. ${r.requester_email} has been told.` }
              : {
                  tone: "done",
                  status: "Approved",
                  text: `Approved as ${decision}. ${r.requester_email} can open ${name} now and has been told.`,
                },
          ),
        onError: (err) => {
          if (conflict(err)) p.onSettle({ tone: "other", text: "Someone else answered this request first. Nothing is left to do." });
        },
      },
    );
  return (
    <RowShell entry={p.entry} detail={detail} settled={p.settled} onDismiss={p.onDismiss}>
      <Actions>
        <Button size="xs" disabled={decide.isPending} onClick={() => send("viewer")}>
          Approve as viewer
        </Button>
        <Button size="xs" variant="outline" disabled={decide.isPending} onClick={() => send("editor")}>
          <span className="sm:hidden">As editor</span>
          <span className="hidden sm:inline">Approve as editor</span>
        </Button>
        <Button size="xs" variant="ghost" disabled={decide.isPending} onClick={() => send("decline")}>
          Decline
        </Button>
      </Actions>
      {decide.error && !conflict(decide.error) && <Refusal text={errorText(decide.error)} />}
    </RowShell>
  );
}

// --- Replying in place ------------------------------------------------------

/** InlineReply posts a reply to a thread from its row. */
function InlineReply({
  threadId,
  to,
  onSent,
  onCancel,
}: {
  threadId: string;
  to: string;
  onSent: () => void;
  onCancel: () => void;
}) {
  const append = useAppendThreadEvent();
  const [body, setBody] = useState("");
  return (
    <div className="space-y-2 pt-1">
      <Textarea
        rows={2}
        aria-label={`Reply to ${to}`}
        placeholder={`Reply to ${to}`}
        value={body}
        onChange={(e) => setBody(e.target.value)}
      />
      <Actions>
        <Button
          size="xs"
          disabled={append.isPending || body.trim() === ""}
          onClick={() =>
            append.mutate({ threadId, event_type: "comment", body: body.trim() }, { onSuccess: () => onSent() })
          }
        >
          Send
        </Button>
        <Button size="xs" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </Actions>
      {append.error && <Refusal text={`Your reply was not sent: ${errorText(append.error)}`} />}
    </div>
  );
}

// --- Feedback ---------------------------------------------------------------

/** feedbackText is what a feedback row reads: who wrote on what, its first message, and the item's sign-off. */
function feedbackText(e: WaitingEntry, t: ThreadWithMeta) {
  const author = t.author_email;
  const detail = [`${author} on ${aboutText(e)}.`, repliesText(t.event_count)].filter(Boolean).join(" ");
  const excerpt = t.first_message && t.first_message !== e.title ? `${author}: ${t.first_message}` : undefined;
  return { detail, excerpt, signoff: signoffTargetOf(t.target_type, e.about?.id) };
}

export function FeedbackRow(p: RowProps) {
  const t = p.entry.record as ThreadWithMeta;
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const update = useUpdateThread();
  const ask = useRequestValidation();
  const [replying, setReplying] = useState(false);
  const [sent, setSent] = useState(false);
  const author = t.author_email;
  const { detail, excerpt, signoff } = feedbackText(p.entry, t);
  const mayAsk = author.toLowerCase() !== me && t.validation_state !== "pending";
  const changeStatus = (status: ThreadStatus) =>
    update.mutate(
      { id: t.id, status },
      {
        onSuccess: (res) =>
          p.onSettle({
            tone: "done",
            status: STATUS_LABEL[status],
            text: `${STATUS_LABEL[status]}. ${toldText(res.status_notice, author)} Open the thread to undo it.`,
          }),
      },
    );
  return (
    <RowShell
      entry={p.entry}
      badge={STATUS_LABEL[t.status]}
      extra={signoff && <SignoffBadge targetType={signoff.targetType} id={signoff.id} />}
      detail={detail}
      excerpt={excerpt}
      settled={p.settled}
      onDismiss={p.onDismiss}
    >
      {replying ? (
        <InlineReply
          threadId={t.id}
          to={author}
          onSent={() => {
            setReplying(false);
            setSent(true);
          }}
          onCancel={() => setReplying(false)}
        />
      ) : (
        <Actions>
          <Button size="xs" variant="outline" onClick={() => setReplying(true)}>
            Reply
          </Button>
          <StatusMenu status={t.status} disabled={update.isPending} onChange={changeStatus} />
          {mayAsk && (
            <Button
              size="xs"
              variant="outline"
              disabled={ask.isPending}
              className="hidden sm:inline-flex"
              onClick={() =>
                ask.mutate(t.id, {
                  onSuccess: () =>
                    p.onSettle({ tone: "done", text: `Asked ${author} to validate. It is in their Waiting on you list.` }),
                })
              }
            >
              Ask {author} to validate
            </Button>
          )}
          <Button size="xs" variant="ghost" className="hidden sm:inline-flex" onClick={() => p.onOpenThread(t.id)}>
            Open thread
          </Button>
        </Actions>
      )}
      {sent && !replying && <p className="text-sm text-muted-foreground">Reply sent.</p>}
      {update.error && <Refusal text={errorText(update.error)} />}
      {ask.error && <Refusal text={errorText(ask.error)} />}
    </RowShell>
  );
}

// --- Mention ----------------------------------------------------------------

export function MentionRow(p: RowProps) {
  const n = p.entry.record as NotificationItem;
  const markRead = useMarkNotificationsRead();
  const [replying, setReplying] = useState(false);
  const on = n.item_title ? `On “${n.item_title}”.` : "";
  const detail = [on, n.excerpt ? `“${n.excerpt}”` : ""].filter(Boolean).join(" ");
  const read = (text: string) => markRead.mutate([n.id], { onSuccess: () => p.onSettle({ tone: "done", text }) });
  return (
    <RowShell entry={p.entry} detail={detail || undefined} settled={p.settled} onDismiss={p.onDismiss}>
      {replying && n.item_id ? (
        <InlineReply
          threadId={n.item_id}
          to={n.actor || "them"}
          onSent={() => read("Reply sent. Marked read.")}
          onCancel={() => setReplying(false)}
        />
      ) : (
        <Actions>
          {n.item_id && (
            <Button size="xs" variant="outline" onClick={() => setReplying(true)}>
              Reply
            </Button>
          )}
          <Button size="xs" variant="ghost" disabled={markRead.isPending} onClick={() => read("Marked read.")}>
            Mark read
          </Button>
        </Actions>
      )}
      {markRead.error && <Refusal text={errorText(markRead.error)} />}
    </RowShell>
  );
}

// --- Validation -------------------------------------------------------------

export function ValidationRow(p: RowProps) {
  const t = p.entry.record as ThreadWithMeta;
  const respond = useRespondValidation();
  const [disputing, setDisputing] = useState(false);
  const [reason, setReason] = useState("");
  const send = (result: "validated" | "disputed") =>
    respond.mutate(
      { threadId: t.id, result, reason: result === "disputed" ? reason.trim() : undefined },
      {
        onSuccess: () =>
          p.onSettle(
            result === "validated"
              ? { tone: "done", status: "Validated", text: "Validated. Thank you for confirming." }
              : { tone: "done", status: "Disputed", text: "Disputed. The thread is open again." },
          ),
      },
    );
  const entry = { ...p.entry, title: `Is “${p.entry.title}” fixed?` };
  const detail = `Feedback you raised on ${aboutText(p.entry)} was marked ${STATUS_LABEL[t.status]}, and you are asked to confirm.`;
  return (
    <RowShell entry={entry} detail={detail} settled={p.settled} onDismiss={p.onDismiss}>
      {disputing ? (
        <div className="space-y-2 pt-1">
          <Textarea
            rows={2}
            aria-label="Dispute reason"
            placeholder="What is still wrong? (required to dispute)"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
          <Actions>
            <Button size="xs" variant="destructive" disabled={respond.isPending || reason.trim() === ""} onClick={() => send("disputed")}>
              Dispute
            </Button>
            <Button size="xs" variant="ghost" onClick={() => setDisputing(false)}>
              Cancel
            </Button>
          </Actions>
        </div>
      ) : (
        <Actions>
          <Button size="xs" disabled={respond.isPending} onClick={() => send("validated")}>
            Validate
          </Button>
          <Button size="xs" variant="outline" disabled={respond.isPending} onClick={() => setDisputing(true)}>
            Dispute
          </Button>
          <Button size="xs" variant="ghost" onClick={() => p.onOpenThread(t.id)}>
            Open thread
          </Button>
        </Actions>
      )}
      {respond.error && <Refusal text={errorText(respond.error)} />}
    </RowShell>
  );
}

// --- Insight ----------------------------------------------------------------

export function InsightRow(p: RowProps) {
  const entry = { ...p.entry, title: `“${p.entry.title}”` };
  const detail = `${p.entry.asked_by ? `Captured by ${p.entry.asked_by}. ` : ""}Waiting for review.`;
  return (
    <RowShell entry={entry} detail={detail} settled={p.settled} onDismiss={p.onDismiss}>
      <Actions>
        <Button size="xs" variant="outline" onClick={() => p.onNavigate(portalPath(p.entry.link))}>
          Open review
        </Button>
      </Actions>
    </RowShell>
  );
}

/** WaitingRow is the row for an entry's kind. */
export function WaitingRow(p: RowProps) {
  switch (p.entry.kind) {
    case "approval":
      return <ApprovalRow {...p} />;
    case "access_request":
      return <AccessRequestRow {...p} />;
    case "feedback":
      return <FeedbackRow {...p} />;
    case "mention":
      return <MentionRow {...p} />;
    case "validation":
      return <ValidationRow {...p} />;
    case "insight":
      return <InsightRow {...p} />;
  }
}
