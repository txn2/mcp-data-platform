import { ConfirmDialog } from "@/components/ConfirmDialog";
import { useLeaveQuestion } from "@/lib/navigationGuard";

/** Asked before a page with unsaved changes is left, whichever way it is left. */
export function LeaveQuestion() {
  const { open, answer } = useLeaveQuestion();
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(next) => { if (!next) answer(false); }}
      title="Leave without saving?"
      description="Your changes on this page will be lost."
      confirmLabel="Leave without saving"
      cancelLabel="Keep editing"
      onConfirm={() => answer(true)}
    />
  );
}
