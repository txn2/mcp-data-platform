import { decidedFirst, deletePrompt, takeOfferBack, useChangePrompt } from "@/api/prompts/prompts";
import type { PromptDetail } from "@/api/prompts/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { quoted, titleOf } from "../parts/words";

// The questions the page of a prompt asks before something is gone.

export function DeletePrompt({ prompt: p, onClose, onDeleted }: { prompt: PromptDetail; onClose: () => void; onDeleted: () => void }) {
  const remove = useChangePrompt(() => deletePrompt(p.id, p.library || !p.mine));
  const name = titleOf(p);
  const run = async () => {
    await remove.mutateAsync(undefined).catch((e: Error) => { throw new Error(`The prompt could not be deleted: ${e.message}`); });
    toast({ text: `${quoted(name)} deleted` });
    onDeleted();
  };
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={`Delete ${nameInTitle(name, "prompt")}?`}
      name={name}
      description={<p>{p.library ? `It can no longer be run.${p.runs === undefined ? "" : ` It was run ${plural(p.runs, "time")}.`}` : "You and the people you shared it with can no longer run it."} This cannot be undone.</p>}
      confirmLabel="Delete prompt"
      cancelLabel="Cancel"
      onConfirm={run}
    />
  );
}

export function TakeBack({ prompt, onClose }: { prompt: PromptDetail; onClose: () => void }) {
  const back = useChangePrompt(() => takeOfferBack(prompt.id));
  const run = async () => {
    const said = await back.mutateAsync(undefined).then(() => "Request withdrawn", (e: Error) => {
      const first = decidedFirst(e);
      if (!first) throw new Error(`The request could not be withdrawn: ${e.message}`);
      return first.approved ? "The request was already approved" : "The request was already declined";
    });
    toast({ text: said });
    onClose();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Withdraw this request?"
      description={<p>The request is removed from the administrators’ list. You can submit it again later.</p>}
      confirmLabel="Withdraw"
      busyLabel="Withdrawing…"
      cancelLabel="Cancel"
      onConfirm={run}
    />
  );
}
