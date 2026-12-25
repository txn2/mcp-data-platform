import { useAnswerRequest, type RequestRow } from "@/api/portal/hooks/requests";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";

/** Asks before a request is taken back, which cannot be undone. */
export function WithdrawDialog({ request, onClose }: { request: Pick<RequestRow, "id" | "asks">; onClose: () => void }) {
  const answer = useAnswerRequest();
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title="Withdraw this request?"
      description={<><p><b className="text-foreground">{request.asks}</b></p><p>The request is cancelled and nothing changes. You can make a new request later.</p></>}
      confirmLabel="Withdraw it"
      busyLabel="Withdrawing…"
      cancelLabel="Keep it"
      destructive
      onConfirm={async () => {
        await answer.mutateAsync({ id: request.id, answer: "withdraw" });
        onClose();
        toast({ text: "The request is withdrawn" });
      }}
    />
  );
}
