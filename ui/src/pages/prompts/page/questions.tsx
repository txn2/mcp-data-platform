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
    await remove.mutateAsync(undefined).catch((e: Error) => { throw new Error(`The prompt was not deleted: ${e.message}`); });
    toast({ text: `${quoted(name)} is deleted` });
    onDeleted();
  };
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={`Delete ${nameInTitle(name, "prompt")}?`}
      name={name}
      description={<p>{p.library ? `Nobody can run it any more. It ran ${plural(p.runs, "time")}.` : "You can no longer run it, and neither can people you shared it with."} This cannot be undone.</p>}
      confirmLabel="Delete the prompt"
      cancelLabel="Cancel"
      onConfirm={run}
    />
  );
}

export function TakeBack({ prompt, onClose }: { prompt: PromptDetail; onClose: () => void }) {
  const back = useChangePrompt(() => takeOfferBack(prompt.id));
  const run = async () => {
    const said = await back.mutateAsync(undefined).then(() => "The request is taken back", (e: Error) => {
      const first = decidedFirst(e);
      if (!first) throw new Error(`The request was not taken back: ${e.message}`);
      return first.approved ? "It was approved a moment ago" : "It was refused a moment ago";
    });
    toast({ text: said });
    onClose();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Take the request back?"
      description={<p>The administrator no longer sees it. You can ask again later.</p>}
      confirmLabel="Take it back"
      busyLabel="Taking it back…"
      cancelLabel="Keep the request"
      onConfirm={run}
    />
  );
}
