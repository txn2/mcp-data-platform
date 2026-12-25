import { useState, type ReactNode } from "react";

import { changedSince, sayBulk, toastWithUndo } from "@/api/changes";
import { undoOf, useDecide, useDecideMany, useReadAgain, useRefreshInsights, useTakeBack, type Decide, type Insight, type InsightDetail, type InsightsOf, type Picked } from "@/api/portal/hooks/insights";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { messageOf, orSay } from "../parts/sending";
import { CorrectForm, DeclineForm, OutdatedForm } from "./InsightForms";
import { NewerQuestion } from "./Newer";
import { short, STATUS, wordOf } from "./words";

type Asked =
  | { what: "decline" | "outdate" | "correct" | "take-back"; insight: Insight; /** Its text now, which is not the one that was read before. */ newer?: InsightDetail }
  | { what: "decline-many" | "approve-many"; picked: Picked }
  | { what: "newer"; insights: InsightDetail[]; decline?: string };

/** So many that were corrected meanwhile are shown at once. The others are left in the list. */
const SHOWN_AGAIN = 20;

const versionsOf = (insights: Insight[]): Picked => new Map(insights.map((i) => [i.id, i.version]));

const DID = { approve: "Approved", decline: "Declined", outdated: "Marked as outdated" } as const;

const quoted = (insight: Insight) => `“${short(insight.name)}”`;

interface Options {
  of: InsightsOf;
  state: ListState;
  /** One was decided. `next` is the one after it in the list. */
  onDecided?: (next: string | undefined) => void;
  onTakenBack?: () => void;
  onManyDone?: () => void;
}

/** Everything that is done with insights, the same from the list and from the page of one. */
export function useInsightActions({ of, state, onDecided, onTakenBack, onManyDone }: Options): InsightActions {
  const [asked, setAsked] = useState<Asked | null>(null);
  const decide = useDecide(of, state);
  const many = useDecideMany();
  const takeBack = useTakeBack();
  const refresh = useRefreshInsights();
  const readAgain = useReadAgain();
  const close = () => setAsked(null);

  const send = async (body: Decide, insight: Insight) => {
    const { insight: decided, next } = await decide.mutateAsync(body);
    close();
    const end = of === "review" && !next && onDecided ? ". Nothing else waits" : "";
    toastWithUndo(`${DID[body.decision]}: ${quoted(insight)}${end}`, undoOf(decided.undo), refresh);
    onDecided?.(next);
  };

  /**
   * Another text is there than the one that was decided about, so nothing was decided. Answers the insight as it is
   * now, or nothing when somebody else decided about it or another note replaced it, which is said.
   */
  const meanwhile = async (insight: Insight, may: "approve" | "decline" | "outdate") => {
    const now = await readAgain(insight.id);
    if (now.may[may]) return now;
    close();
    if (now.status === "outdated" && !now.decision) toast({ text: `Another note replaced ${quoted(insight)} before you decided${now.replaced_by?.name ? `: “${short(now.replaced_by.name)}”` : ""}` });
    else toast({ text: `Somebody decided about ${quoted(insight)} before you. It is now: ${wordOf(STATUS, now.status)}` });
    return undefined;
  };

  /** From a form, which stays open with the new text and with what was typed. */
  const sendForm = async (what: "decline" | "outdate", body: Decide, insight: Insight) => {
    try {
      await send(body, insight);
    } catch (error) {
      if (!changedSince(error)) throw error;
      const newer = await meanwhile(insight, what);
      if (newer) setAsked({ what, insight: newer, newer });
    }
  };

  const approve = async (insight: Insight) => {
    try {
      await send({ insight, decision: "approve" }, insight);
    } catch (error) {
      if (changedSince(error) && !(await meanwhile(insight, "approve"))) return;
      throw error;
    }
  };

  /** The ones that were left out because they were corrected, as they are now. */
  const corrected = async (skipped: string[], picked: Picked) => {
    const now = await Promise.all(skipped.slice(0, SHOWN_AGAIN).map((id) => readAgain(id).catch(() => undefined)));
    return now.filter((i) => i !== undefined && i.may.approve && i.version !== picked.get(i.id)) as InsightDetail[];
  };

  const sendMany = async (picked: Picked, decline?: string) => {
    const result = await many.mutateAsync({ picked, decline });
    const newer = await corrected(result.skipped.map((s) => s.id), picked);
    if (newer.length) setAsked({ what: "newer", insights: newer, decline });
    else close();
    onManyDone?.();
    toastWithUndo(sayBulk(result, ["insight", "insights"], decline === undefined ? "approved" : "declined"), undoOf(result.undo), refresh);
  };

  const takeItBack = async (insight: Insight) => {
    const { undo } = await takeBack.mutateAsync(insight.id);
    close();
    toastWithUndo("The insight is taken back", undoOf(undo), refresh);
    onTakenBack?.();
  };

  return {
    approve,
    approveInList: (insight) => approve(insight).catch(async (error: unknown) => {
      if (!changedSince(error)) return sayNotApproved(insight, error);
      setAsked({ what: "newer", insights: [await readAgain(insight.id)] });
    }).catch((error: unknown) => sayNotApproved(insight, error)),
    approving: decide.isPending && decide.variables.decision === "approve" ? decide.variables.insight.id : null,
    ask: (what, insight) => setAsked({ what, insight }),
    askMany: (what, picked) => setAsked({ what, picked }),
    open: asked !== null,
    dialogs: asked && <Dialogs asked={asked} onClose={close} send={sendForm} sendMany={sendMany} takeItBack={takeItBack} refresh={refresh} />,
    refresh,
  };
}

export interface InsightActions {
  /** Fails when it was not saved. The page then shows the text as it is now. */
  approve: (insight: Insight) => Promise<void>;
  /** The same from a row, where a text that was corrected meanwhile is shown by itself. */
  approveInList: (insight: Insight) => Promise<void>;
  /** The one that is being approved now. */
  approving: string | null;
  ask: (what: "decline" | "outdate" | "correct" | "take-back", insight: Insight) => void;
  askMany: (what: "decline-many" | "approve-many", picked: Picked) => void;
  /** A form or a question is open. */
  open: boolean;
  dialogs: ReactNode;
  refresh: () => void;
}

interface DialogsProps {
  asked: Asked;
  onClose: () => void;
  send: (what: "decline" | "outdate", body: Decide, insight: Insight) => Promise<void>;
  sendMany: (picked: Picked, decline?: string) => Promise<void>;
  takeItBack: (insight: Insight) => Promise<void>;
  refresh: () => void;
}

function Dialogs({ asked, onClose, send, sendMany, takeItBack, refresh }: DialogsProps) {
  if (asked.what === "newer") return <NewerQuestion insights={asked.insights} declining={asked.decline !== undefined} onDecide={() => sendMany(versionsOf(asked.insights), asked.decline)} onClose={onClose} />;
  if ("picked" in asked) {
    const { size } = asked.picked;
    if (asked.what === "decline-many") return <DeclineForm count={size} onSend={(note) => sendMany(asked.picked, note)} onClose={onClose} />;
    return (
      <ConfirmDialog
        open
        onOpenChange={onClose}
        title={`Approve ${plural(size, "insight")}?`}
        description="This confirms that all of these insights are true. No page or table is changed yet."
        confirmLabel="Approve"
        cancelLabel="Look again"
        onConfirm={() => orSay("They were not approved", () => sendMany(asked.picked))}
      />
    );
  }
  const { what, insight, newer } = asked;
  switch (what) {
    case "decline":
      return <DeclineForm insight={insight} newer={newer} onSend={(note) => send("decline", { insight, decision: "decline", note }, insight)} onClose={onClose} />;
    case "outdate":
      return <OutdatedForm insight={insight} newer={newer} onSend={(body) => send("outdate", { insight, decision: "outdated", ...body }, insight)} onClose={onClose} />;
    case "correct":
      return (
        <CorrectForm
          id={insight.id}
          onClose={onClose}
          onSaved={(saved) => {
            onClose();
            toastWithUndo(insight.status === "declined" ? "Sent again. It waits for a review" : "Saved. The people who review see it as it is now", undoOf(saved.undo), refresh);
          }}
        />
      );
    case "take-back":
      return (
        <ConfirmDialog
          open
          onOpenChange={onClose}
          title="Take this insight back?"
          name={insight.name}
          description="The insight is removed from your list and from the review list. Your assistant will stop using it."
          confirmLabel="Take it back"
          busyLabel="Taking it back…"
          cancelLabel="Keep it"
          onConfirm={() => orSay("It was not taken back", () => takeItBack(insight))}
        />
      );
  }
}

/** Why an insight was not approved, for the list, which has no other place to say it. */
function sayNotApproved(insight: Insight, error: unknown): void {
  toast({ text: `Not approved: ${quoted(insight)}. ${messageOf(error)}` });
}
