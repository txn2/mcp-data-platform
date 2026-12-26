import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { sayBulk, toastWithUndo } from "@/api/changes";
import { againPrompts, undoOf, useBulkPrompts } from "@/api/prompts/prompts";
import type { PromptRow } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { plural } from "@/lib/values";
import { PROMPTS, quoted, subject } from "../parts/words";
import { settledGroup, useGroupSource } from "../parts/useGroupSource";

type Where = "in" | "out";

const stays = (n: number) => (n === 1 ? "1 prompt stays where it is, because you cannot move it." : `${plural(n, "prompt")} stay where they are, because you cannot move them.`);

/** What is asked, and what is done with the answer. */
function useMove(rows: PromptRow[], admin: boolean, onDone: () => void) {
  const movable = rows.filter((r) => admin || r.may_change);
  const [where, setWhere] = useState<Where>("in");
  const [to, setTo] = useState<{ id: string; name: string } | null>(null);
  const move = useBulkPrompts(admin);
  const qc = useQueryClient();
  const into = where === "in" ? to : null;
  const said = (on: PromptRow[]) => `${subject(on)} ${on.length === 1 ? "is" : "are"} now in ${into ? quoted(into.name) : "no collection"}`;
  const save = () => move.mutate({ action: "collection", ids: movable.map((r) => r.id), args: async () => ({ collection_id: await settledGroup(into?.id ?? "") }) }, {
    onSuccess: (done) => {
      const text = done.skipped.length === 0 ? said(movable.filter((r) => done.applied.includes(r.id))) : sayBulk(done, PROMPTS, "moved");
      toastWithUndo(text, undoOf(done), () => void againPrompts(qc));
      onDone();
    },
  });
  return { where, setWhere, to, setTo, save, move, left: rows.length - movable.length, hasOne: movable.some((r) => r.collection_id) };
}

/** Moves prompts into a collection, or out of theirs. */
export function MoveSheet({ rows, admin = false, onClose, onDone }: { rows: PromptRow[]; admin?: boolean; onClose: () => void; onDone: () => void }) {
  const { where, setWhere, to, setTo, save, move, left, hasOne } = useMove(rows, admin, onDone);
  return (
    <Sheet
      open
      kind="small"
      title="Move to a collection"
      about={subject(rows)}
      onClose={onClose}
      dirty={to !== null || where === "out"}
      busy={move.isPending}
      onSubmit={save}
      failure={move.error && `Nothing was moved: ${move.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={move.isPending && "Moving…"}>Move</Button></>}
    >
      {hasOne && <RadioField label="Where" value={where} onChange={setWhere} options={[{ value: "in", label: "Into a collection" }, { value: "out", label: "Out of its collection", help: "The prompt stays, in no collection." }]} />}
      {where === "in" && <Into now={rows.length === 1 ? rows[0]?.collection_id : undefined} left={left} to={to} onTo={setTo} />}
    </Sheet>
  );
}

type To = { id: string; name: string } | null;

function Into({ now, left, to, onTo }: { now?: string; left: number; to: To; onTo: (to: To) => void }) {
  return <PickOneField label="Collection" required missing="Choose a collection." help={left > 0 ? stays(left) : undefined} source={useGroupSource(now)} value={to?.id ?? null} onChange={(id, item) => onTo(id === null ? null : { id, name: item?.name ?? "" })} />;
}
