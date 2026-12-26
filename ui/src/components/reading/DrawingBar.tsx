import { useState } from "react";

import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/text-field";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useSending } from "@/lib/useSending";

/** For a drawing that is changed where it is shown: nothing is kept until it is saved here. */
export function DrawingBar({ mostWhy, onSave, onDiscard }: { mostWhy: number; onSave: (why: string) => Promise<unknown>; onDiscard: () => void }) {
  const [why, setWhy] = useState("");
  const sending = useSending("The drawing was not saved. Your changes are still here");
  useUnsavedChangesGuard(true);
  const long = [...why].length > mostWhy;
  return (
    <div className="grid gap-2 border-b px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <span role="status" className="min-w-0 flex-1">Unsaved changes</span>
        <Button type="button" variant="outline" disabled={sending.busy} onClick={onDiscard}>Discard</Button>
        <Button type="button" busy={sending.busy && "Saving…"} reason={long && "The description of the change is too long."} onClick={() => sending.run(() => onSave(why), { onDone: () => {} })}>Save</Button>
      </div>
      <TextField label="Describe the change" max={mostWhy} value={why} onChange={setWhy} />
      {sending.failure && <p role="alert" className="text-destructive">{sending.failure}</p>}
    </div>
  );
}
