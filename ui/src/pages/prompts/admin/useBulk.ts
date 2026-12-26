import { useQueryClient } from "@tanstack/react-query";

import { sayBulk, toastWithUndo } from "@/api/changes";
import { againPrompts, undoOf, useBulkPrompts } from "@/api/prompts/prompts";
import type { PromptRow } from "@/api/prompts/types";
import { toast } from "@/lib/toast";
import { PROMPTS } from "../parts/words";

export interface Change {
  action: "owner" | "people" | "collection" | "off" | "on" | "outdated" | "replace" | "again" | "approve" | "delete";
  rows: PromptRow[];
  args?: object;
  /** What is said when all of them were changed. */
  said: (rows: PromptRow[]) => string;
  /** "moved", for "2 prompts moved. 1 was not: it is a draft." */
  did: string;
}

/** Changes one prompt or several, and says what became of them, with Undo where the server has it. */
export function useBulk(onDone?: () => void) {
  const change = useBulkPrompts(true);
  const qc = useQueryClient();
  const run = async ({ action, rows, args, said, did }: Change) => {
    const done = await change.mutateAsync({ action, ids: rows.map((r) => r.id), args });
    const applied = rows.filter((r) => done.applied.includes(r.id));
    toastWithUndo(done.skipped.length === 0 ? said(applied) : sayBulk(done, PROMPTS, did), undoOf(done), () => void againPrompts(qc));
    onDone?.();
  };
  /** For a line of a menu, which has nowhere to show a refusal. */
  const now = (what: Change) => void run(what).catch((e: Error) => toast({ text: `The change could not be saved: ${e.message}` }));
  return { run, now, busy: change.isPending, error: change.error, reset: change.reset };
}
