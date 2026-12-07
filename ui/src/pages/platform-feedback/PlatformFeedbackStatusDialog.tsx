import { useState } from "react";
import {
  PLATFORM_FEEDBACK_STATUSES,
  useSetPlatformFeedbackStatus,
  type PlatformFeedbackItem,
  type PlatformFeedbackStatus,
} from "@/api/admin/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { STATUS_LABELS, postTitle } from "./platformFeedbackFormat";

// The server's limits on what closing a post says (internal/platformfeedback).
export const MAX_RELEASE = 100;
export const MAX_REASON = 1000;

const HINTS: Record<PlatformFeedbackStatus, string> = {
  open: "Waiting for a decision.",
  planned: "Near-duplicates keep counting on it.",
  done: "An agent that posts this again is told which release has it.",
  declined: "An agent that posts this again is told the reason.",
};

/**
 * statusProblem is what stops a status change from being saved, as the server
 * would refuse it: a release for shipped and a reason for declined, each within
 * its limit. Empty when the change can be saved.
 */
export function statusProblem(status: PlatformFeedbackStatus, release: string, reason: string): string {
  const rel = release.trim();
  const why = reason.trim();
  if (status === "done" && rel === "") return "Shipped needs the release it went out in.";
  if (status === "done" && new TextEncoder().encode(rel).length > MAX_RELEASE) return `A release is at most ${MAX_RELEASE} characters.`;
  if (status === "declined" && why === "") return "Declined needs a reason.";
  if (status === "declined" && new TextEncoder().encode(why).length > MAX_REASON) return `A reason is at most ${MAX_REASON} characters.`;
  return "";
}

// PlatformFeedbackStatusDialog moves a post to a status (#2885): shipped names
// the release that has it and declined names the reason, since an agent that
// posts it again is told either.
export function PlatformFeedbackStatusDialog({
  post,
  initial,
  onClose,
}: {
  post: PlatformFeedbackItem;
  /** The status chosen when the dialog opens; the post's own by default. */
  initial?: PlatformFeedbackStatus;
  onClose: () => void;
}) {
  const save = useSetPlatformFeedbackStatus(post.id);
  const [status, setStatus] = useState<PlatformFeedbackStatus>(initial ?? post.status);
  const [release, setRelease] = useState(post.status_release ?? "");
  const [reason, setReason] = useState(post.status_reason ?? "");
  const [tried, setTried] = useState(false);
  const problem = statusProblem(status, release, reason);
  const unchanged = isUnchanged(post, status, release, reason);

  const submit = () => {
    setTried(true);
    if (problem) return;
    save.mutate(
      {
        status,
        ...(status === "done" ? { release: release.trim() } : {}),
        ...(status === "declined" ? { reason: reason.trim() } : {}),
      },
      { onSuccess: onClose },
    );
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>Change status</DialogTitle>
          <DialogDescription className="line-clamp-2 wrap-anywhere">{postTitle(post)}</DialogDescription>
        </DialogHeader>
        <fieldset className="space-y-2">
          <legend className="sr-only">Status</legend>
          {PLATFORM_FEEDBACK_STATUSES.map((s) => (
            <StatusOption key={s} value={s} checked={status === s} onPick={() => setStatus(s)}>
              {s === "done" && status === "done" && (
                <Input
                  aria-label="Release"
                  placeholder="v1.172.0"
                  value={release}
                  maxLength={MAX_RELEASE}
                  onChange={(e) => setRelease(e.target.value)}
                />
              )}
              {s === "declined" && status === "declined" && (
                <Textarea
                  aria-label="Reason"
                  rows={3}
                  value={reason}
                  maxLength={MAX_REASON}
                  onChange={(e) => setReason(e.target.value)}
                />
              )}
            </StatusOption>
          ))}
        </fieldset>
        {tried && problem && <p className="text-sm text-destructive">{problem}</p>}
        {save.error && (
          <Alert variant="destructive">
            <AlertDescription>{save.error.message}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={unchanged || save.isPending} onClick={submit}>
            Save status
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function isUnchanged(post: PlatformFeedbackItem, status: PlatformFeedbackStatus, release: string, reason: string): boolean {
  return status === post.status && release.trim() === (post.status_release ?? "") && reason.trim() === (post.status_reason ?? "");
}

function StatusOption({
  value,
  checked,
  onPick,
  children,
}: {
  value: PlatformFeedbackStatus;
  checked: boolean;
  onPick: () => void;
  children?: React.ReactNode;
}) {
  return (
    <label className="flex cursor-pointer items-start gap-3 rounded-md border p-3 text-sm has-[:checked]:border-primary">
      <input type="radio" name="platform-feedback-status" value={value} checked={checked} onChange={onPick} className="mt-1" />
      <span className="flex-1 space-y-2">
        <span className="block font-medium">{STATUS_LABELS[value]}</span>
        <span className="block text-xs text-muted-foreground">{HINTS[value]}</span>
        {children}
      </span>
    </label>
  );
}
