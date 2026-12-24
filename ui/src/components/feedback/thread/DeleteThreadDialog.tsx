import type { Thread, ThreadEvent } from "@/api/portal/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";

const NAME_LENGTH = 80;

// DeleteThreadDialog asks before a thread and its replies are deleted (#3550).
export function DeleteThreadDialog({
  thread,
  events,
  deleting,
  failed,
  onClose,
  onConfirm,
}: {
  thread: Thread;
  events: ThreadEvent[] | undefined;
  deleting: boolean;
  failed: boolean;
  onClose: () => void;
  onConfirm: () => void;
}) {
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      destructive
      title="Delete this thread?"
      description={<>{deleteThreadText(thread, events)} To close it and keep it, set it to Resolved.</>}
      confirmLabel="Delete thread"
      loading={deleting}
      error={failed ? "The thread was not deleted. Try again." : null}
      onConfirm={onConfirm}
    />
  );
}

/** deleteThreadText names the thread, by its title or its first message, and
 * counts the replies that go with it. */
export function deleteThreadText(thread: Thread, events: ThreadEvent[] | undefined): string {
  const comments = (events ?? []).filter((e) => e.event_type === "comment");
  const said = (thread.title || comments[0]?.body || "").replace(/\s+/g, " ").trim();
  const name = said ? `“${said.length > NAME_LENGTH ? `${said.slice(0, NAME_LENGTH).trimEnd()}…` : said}”` : "This thread";
  const replies = comments.slice(1).filter((e) => !e.deleted_at).length;
  if (!events) return `${name} and its replies are deleted for everyone. This cannot be undone.`;
  if (replies === 0) return `${name} is deleted for everyone. This cannot be undone.`;
  return `${name} and its ${replies === 1 ? "1 reply" : `${replies} replies`} are deleted for everyone. This cannot be undone.`;
}
