import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { againTables, changeTable, type ScratchDetail } from "@/api/tables/scratch";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { sayCount } from "@/lib/values";
import { useSaveTable } from "./useSaveTable";

type Choice = "newest" | "this";

const choiceOf = (t: ScratchDetail): Choice => (t.follows ? "newest" : "this");

/** Whether the table moves with its file. */
export function FollowSheet({ table, onClose }: { table: ScratchDetail; onClose: () => void }) {
  const qc = useQueryClient();
  const [now, setNow] = useState(choiceOf(table));
  const { based: t, note, save, send: put } = useSaveTable(table, (theirs) => setNow(choiceOf(theirs)));
  const was = choiceOf(t);
  const moves = now === "newest" && t.version < t.newest_version && t.state !== "stuck";
  const send = () => {
    if (now === was) return onClose();
    put({ follows: now === "newest" }, (after) => {
      const text = after.follows ? "The table follows the file now" : `The table keeps version ${sayCount(after.version)}`;
      toastWithUndo(text, () => changeTable(t.id, { follows: t.follows }, after.base_version), () => againTables(qc, t));
      onClose();
    });
  };
  return (
    <Sheet
      open
      kind="small"
      title="When the file changes"
      dirty={now !== was}
      busy={save.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={note || save.error && <><b>It was not saved.</b> {save.error.message}</>}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={note ? "Choose first which values to keep." : undefined} busy={save.isPending && "Saving…"}>Save</Button></>}
    >
      <RadioField label="What the table shows" value={now} onChange={setNow} options={[{ value: "newest", label: "The table always has the newest version" }, { value: "this", label: "The table keeps this version" }]} />
      {moves && <p className="text-muted-foreground">The table is updated to version {sayCount(t.newest_version)} at once.</p>}
    </Sheet>
  );
}
