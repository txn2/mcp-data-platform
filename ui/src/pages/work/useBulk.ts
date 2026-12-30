import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { changeItems, useChangeItems, WORK, type WorkItem, type WorkPatch } from "@/api/portal/hooks/work";
import { plural } from "@/lib/values";

// One change for several work items of any projects. The server allows or
// refuses each by what the reader may do in its project.

/** The most items one request changes. */
export const MOST = 200;

export interface NotChanged {
  item: WorkItem;
  reason: string;
}

/** What gives an item its values back that a change took. */
function backTo(was: WorkItem, patch: WorkPatch): WorkPatch {
  if (patch.state === undefined) return { ...(patch.assignee !== undefined && { assignee: was.assignee ?? "" }), ...(patch.due !== undefined && { due: was.due ?? "" }) };
  return {
    state: was.state,
    ...(was.state === "blocked" && (was.blocked_by ? { blocked_by: was.blocked_by.id } : { blocked_reason: was.blocked_reason })),
    ...(was.state === "closed" && { outcome: was.outcome ?? "done" }),
  };
}

export function useBulk(items: WorkItem[], onChosen: (ids: string[]) => void) {
  const change = useChangeItems();
  const qc = useQueryClient();
  const [left, setLeft] = useState<NotChanged[]>([]);

  /** `did` is what happened to them: "assigned to Sam Ortiz". */
  const send = async (patch: WorkPatch, did: string) => {
    const sent = new Map(items.map((x) => [x.id, x]));
    const { items: now, refused } = await change.mutateAsync(items.map((x) => ({ ref: x.id, base_version: x.version, ...patch })));
    const kept = refused.flatMap(({ ref, reason }) => (sent.has(ref) ? [{ item: sent.get(ref)!, reason }] : []));
    setLeft(kept);
    onChosen(kept.map((k) => k.item.id));
    if (now.length === 0) return;
    const undo = async () => {
      const answer = await changeItems(now.map((x) => ({ ref: x.id, base_version: x.version, ...backTo(sent.get(x.id)!, patch) })));
      return { not_restored: answer.refused.length };
    };
    toastWithUndo(`${plural(now.length, "item")} ${did}`, undo, () => void qc.invalidateQueries({ queryKey: WORK }));
  };
  return { send, busy: change.isPending, left, onDismiss: () => setLeft([]) };
}
