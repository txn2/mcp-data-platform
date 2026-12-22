import { useState, type ReactNode } from "react";
import { CircleX, RotateCcw, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useCreateThread } from "@/api/portal/hooks/threads";
import { useChangeWork, type WorkItem, type WorkPatch, type WorkState } from "@/api/portal/hooks/work";
import { BlockedDialog, CloseDialog } from "./MoveDialogs";
import { asks, refusedText, type Spot } from "./workModel";

/** Refusal is a move the server refused: the card goes back and says why. */
export interface Refusal {
  id: string;
  title: string;
  text: string;
}

export interface Moves {
  /**
   * request moves an item to a state, beside another item when spot says, asking
   * first when the state needs a reason or an outcome.
   */
  request: (item: WorkItem, to: WorkState, spot?: Spot) => void;
  /** shownState is the state an item is drawn in while its move is with the server. */
  shownState: (item: WorkItem) => WorkState;
  dialog: ReactNode;
  refusal: Refusal | null;
  dismiss: () => void;
}

/**
 * useMoves is how the board, the list and My work move a work item (#3260,
 * #3261). Each move is sent against the version the reader was shown, so a
 * change someone made since is refused (409) rather than overwritten. The card
 * moves at once; a refused move puts it back where the server has it, says why,
 * and the board is read again, so nothing on screen claims a change that did
 * not happen.
 */
export function useMoves(opts: { all: WorkItem[] }): Moves {
  const change = useChangeWork();
  const note = useCreateThread();
  const [asking, setAsking] = useState<{ item: WorkItem; to: WorkState; spot: Spot } | null>(null);
  const [pending, setPending] = useState<Record<string, WorkState>>({});
  const [refusal, setRefusal] = useState<Refusal | null>(null);

  const send = (item: WorkItem, patch: WorkPatch, comment = "") => {
    setAsking(null);
    setRefusal(null);
    setPending((p) => ({ ...p, [item.id]: patch.state ?? item.state }));
    const settle = () =>
      setPending((p) => {
        const { [item.id]: _, ...rest } = p;
        return rest;
      });
    change.mutate(
      { project: item.project, ref: item.id, patch: { ...patch, base_version: item.version } },
      {
        onSuccess: () => {
          if (comment) note.mutate({ kind: "comment", target_type: "knowledge_page", knowledge_page_id: item.id, body: comment });
        },
        onError: (e) => setRefusal({ id: item.id, title: `${item.reference} was not moved`, text: refusedText(e) }),
        onSettled: settle,
      },
    );
  };

  const request = (item: WorkItem, to: WorkState, spot: Spot = {}) => {
    const placing = !!(spot.before || spot.after);
    if (to === item.state) {
      if (placing) send(item, spot);
      return;
    }
    if (asks(to)) setAsking({ item, to, spot });
    else send(item, { state: to, ...spot });
  };

  let dialog: ReactNode = null;
  if (asking?.to === "blocked") {
    dialog = <BlockedDialog item={asking.item} others={opts.all} projectName={asking.item.project_name} onCancel={() => setAsking(null)} onMove={(p) => send(asking.item, { ...p, ...asking.spot })} />;
  } else if (asking?.to === "closed") {
    dialog = <CloseDialog item={asking.item} onCancel={() => setAsking(null)} onClose={(p, n) => send(asking.item, { ...p, ...asking.spot }, n)} />;
  }

  return {
    request,
    shownState: (item) => pending[item.id] ?? item.state,
    dialog,
    refusal,
    dismiss: () => setRefusal(null),
  };
}

/** RefusalToast says a move did not happen and why, with a way to read the board again. */
export function RefusalToast({ refusal, onReload, onDismiss }: { refusal: Refusal | null; onReload: () => void; onDismiss: () => void }) {
  return (
    <div role="status" aria-live="polite" className="fixed bottom-6 right-5 z-50 flex max-w-[calc(100%-2.5rem)] flex-col gap-2.5">
      {refusal && (
        <div className="flex w-[440px] max-w-full items-start gap-2.5 rounded-md border border-l-4 border-l-destructive bg-background p-3 shadow-lg">
          <CircleX className="mt-0.5 size-4 flex-none text-destructive" aria-hidden="true" />
          <div className="flex-1 text-sm">
            <div className="font-medium">{refusal.title}</div>
            <div className="text-muted-foreground">{refusal.text}</div>
          </div>
          <Button size="sm" variant="outline" onClick={onReload}>
            <RotateCcw className="size-3.5" aria-hidden="true" />
            Reload
          </Button>
          <Button size="icon" variant="ghost" className="size-7" aria-label="Dismiss" onClick={onDismiss}>
            <X className="size-3.5" aria-hidden="true" />
          </Button>
        </div>
      )}
    </div>
  );
}
