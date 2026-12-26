import { useState, type ReactNode } from "react";

import { useKnowledgeChange, useUndoKnowledgeChange, type KnowledgeChange, type KnowledgeChangeDetail } from "@/api/portal/hooks/knowledgeChanges";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { messageOf } from "../parts/sending";
import { nameOf, sayInsights, sayWillUndo } from "./words";

const REASON_MAX = 2000;

function sayDone(change: KnowledgeChangeDetail & { insights_back: string[] }): string {
  const back = change.insights_back.length;
  if (back === 0) return `Undone: ${nameOf(change)}`;
  return `Undone: ${nameOf(change)}. ${back === 1 ? "The insight was" : `${back} insights were`} returned to review`;
}

function Fields({ change, onDone, onClose }: { change: KnowledgeChangeDetail; onDone?: () => void; onClose: () => void }) {
  const undo = useUndoKnowledgeChange();
  const [reason, setReason] = useState("");
  const [failure, setFailure] = useState<ReactNode>(null);
  const dirty = reason.trim() !== "";
  useUnsavedChangesGuard(dirty);
  const n = change.insights.length;
  const send = () => {
    setFailure(null);
    undo.mutateAsync({ id: change.id, reason: reason.trim() }).then(
      (done) => {
        toast({ text: sayDone(done) });
        onClose();
        onDone?.();
      },
      // The server says who changed it meanwhile, or why else it stays.
      (error: Error) => setFailure(<><b>The change could not be undone.</b> {messageOf(error)}</>),
    );
  };
  return (
    <Sheet
      open
      kind="small"
      onClose={onClose}
      title="Undo this change?"
      about={`${nameOf(change)}: ${change.how}`}
      dirty={dirty}
      busy={undo.isPending}
      failure={failure}
      onSubmit={send}
      footer={<><Button type="button" variant="outline" disabled={undo.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={undo.isPending && "Undoing…"}>{failure ? "Try again" : "Undo change"}</Button></>}
    >
      <p>
        {sayWillUndo(change)}.
        {n > 0 && <> {sayInsights(n, ["is returned", "are returned"]).replace(/^t/, "T")} to review. To make the change again, approve {n > 1 ? "them" : "it"} and ask an assistant to apply {n > 1 ? "them" : "it"}.</>}
      </p>
      <TextAreaField label="Reason" rows={2} value={reason} onChange={setReason} max={REASON_MAX} help="Shown to the next reviewer." />
    </Sheet>
  );
}

/** Asks before a change is undone, and says what that does. */
export function UndoForm({ change: { id }, onDone, onClose }: { change: Pick<KnowledgeChange, "id">; onDone?: () => void; onClose: () => void }) {
  const { data, isError, refetch } = useKnowledgeChange(id);
  if (data) return <Fields change={data} onDone={onDone} onClose={onClose} />;
  return (
    <Sheet open kind="small" onClose={onClose} dirty={false} title="Undo this change?" footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {isError ? <NotLoaded small what="This change" onRetry={() => void refetch()} /> : <Loading />}
    </Sheet>
  );
}
