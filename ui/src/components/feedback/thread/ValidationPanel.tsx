import { useState } from "react";
import { Check } from "lucide-react";
import { useRespondValidation } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { TextAreaField } from "@/components/ui/text-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { whyNot } from "@/lib/discussion";

/**
 * ValidationPanel asks whoever raised the feedback if it is fixed (#603). A no
 * asks what is still wrong, and opens the thread again.
 */
export function ValidationPanel({ threadId, askedBy }: { threadId: string; /** Who says that it is fixed. */ askedBy?: string }) {
  const respond = useRespondValidation();
  const [asking, setAsking] = useState(false);
  const failed = respond.isError ? `Your answer could not be sent: ${whyNot(respond.error)}` : "";
  return (
    <Note title="Is this fixed?">
      {askedBy && <p>{askedBy} marked this as fixed.</p>}
      {failed && !asking && <p role="alert" className="mt-1 text-destructive">{failed}</p>}
      <div className="mt-2 flex flex-wrap gap-2">
        <Button type="button" disabled={respond.isPending} onClick={() => respond.mutate({ threadId, result: "validated", reason: undefined })}><Check aria-hidden />Yes, fixed</Button>
        <Button type="button" variant="outline" disabled={respond.isPending} onClick={() => setAsking(true)}>No, not fixed</Button>
      </div>
      {asking && <StillWrong busy={respond.isPending} failed={failed} onClose={() => setAsking(false)} onSend={(reason) => respond.mutate({ threadId, result: "disputed", reason })} />}
    </Note>
  );
}

function StillWrong({ busy, failed, onClose, onSend }: { busy: boolean; failed: string; onClose: () => void; onSend: (reason: string) => void }) {
  const [reason, setReason] = useState("");
  return (
    <Sheet
      open
      kind="small"
      title="What is not fixed?"
      dirty={reason.trim() !== ""}
      busy={busy}
      onClose={onClose}
      onSubmit={() => reason.trim() && onSend(reason.trim())}
      failure={failed}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Sending…"}>Send</Button></>}
    >
      <TextAreaField label="Description" help="Shown to the owner. The thread will be reopened." required value={reason} onChange={setReason} max={10_000} />
    </Sheet>
  );
}
