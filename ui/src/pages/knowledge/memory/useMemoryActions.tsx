import { useState, type ReactNode } from "react";
import { Check, EyeOff, Pencil, Trash2, Undo2 } from "lucide-react";

import { sayBulk, toastWithUndo } from "@/api/changes";
import { undoOf } from "@/api/portal/hooks/insights";
import { useDeleteMemory, useForgetMany, useMemoryStep, useRefreshMemories, type Memory, type MemoryStep } from "@/api/portal/hooks/memories";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import type { Action } from "@/components/ui/action-menu";
import { toast } from "@/lib/toast";
import { messageOf, orSay } from "../parts/sending";
import { CorrectMemory } from "./CorrectMemory";
import { sayForgotten } from "./words";

const SAID: Record<MemoryStep, (memory: Memory) => string> = {
  "still-right": () => "Noted as still right",
  forget: sayForgotten,
  remember: () => "Your assistant remembers it again",
};

export interface MemoryActions {
  /** The step that is being saved. */
  running: MemoryStep | null;
  step: (memory: Memory, step: MemoryStep) => void;
  correct: (memory: Memory) => void;
  remove: (memory: Memory) => void;
  forgetMany: (ids: string[], after: () => void) => void;
  forgetting: boolean;
  dialogs: ReactNode;
}

/** What is done with memories, the same from the list and from the page of one. */
export function useMemoryActions(onDeleted: () => void = () => undefined): MemoryActions {
  const [asked, setAsked] = useState<{ what: "correct" | "delete"; memory: Memory } | null>(null);
  const change = useMemoryStep();
  const many = useForgetMany();
  const remove = useDeleteMemory();
  const refresh = useRefreshMemories();
  const close = () => setAsked(null);
  const notSaved = (error: Error) => toast({ text: `It was not saved: ${messageOf(error)}` });

  return {
    running: change.isPending ? change.variables.step : null,
    step: (memory, step) => change.mutate({ id: memory.id, step }, { onSuccess: (now) => toastWithUndo(SAID[step](memory), undoOf(now.undo), refresh), onError: notSaved }),
    correct: (memory) => setAsked({ what: "correct", memory }),
    remove: (memory) => setAsked({ what: "delete", memory }),
    forgetMany: (ids, after) => many.mutate(ids, {
      onSuccess: (result) => {
        after();
        toastWithUndo(sayBulk(result, ["memory", "memories"], "forgotten"), undoOf(result.undo), refresh);
      },
      onError: notSaved,
    }),
    forgetting: many.isPending,
    dialogs: (
      <>
        {asked?.what === "correct" && <CorrectMemory id={asked.memory.id} onClose={close} />}
        <ConfirmDialog
          open={asked?.what === "delete"}
          onOpenChange={close}
          title="Delete this memory permanently?"
          description={<><p className="font-medium text-foreground">{asked?.memory.name}</p><p>It cannot be brought back.{asked?.memory.insight && " The insight goes with it. What was already written into pages and tables stays."}</p></>}
          confirmLabel="Delete permanently"
          busyLabel="Deleting…"
          cancelLabel="Keep it"
          destructive
          onConfirm={async () => {
            await orSay("The memory was not deleted", () => remove.mutateAsync(asked!.memory.id));
            close();
            toast({ text: "The memory is deleted" });
            onDeleted();
          }}
        />
      </>
    ),
  };
}

/** What can be done with one memory, by how it stands. What deletes it is apart from the rest. */
export function memoryMenu(memory: Memory, actions: MemoryActions): { actions: Action[]; destructive: Action[] } {
  const { may } = memory;
  const step = (id: MemoryStep) => () => actions.step(memory, id);
  const all: (Action | false)[] = [
    may.still_right && { id: "still-right", label: "It is still right", icon: Check, onSelect: step("still-right") },
    may.correct && { id: "correct", label: "Correct it…", icon: Pencil, onSelect: () => actions.correct(memory) },
    may.forget && { id: "forget", label: "Forget it", icon: EyeOff, onSelect: step("forget") },
    may.remember && { id: "remember", label: "Remember it again", icon: Undo2, onSelect: step("remember") },
  ];
  return {
    actions: all.filter((a) => a !== false),
    destructive: may.delete ? [{ id: "delete", label: "Delete permanently…", icon: Trash2, onSelect: () => actions.remove(memory) }] : [],
  };
}
