import { useMemo, useState } from "react";
import { SheetButtons } from "../parts";
import { SquareCheck } from "lucide-react";

import { findWork, type WorkItem, type WorkOutcome } from "@/api/portal/hooks/work";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { nearDay, NOTE_MAX, REASON_MAX, short, stateOf } from "./workWords";

// What is asked before a work item goes to Blocked or to Closed (#3318).

/** What the questions were answered with. */
export interface MoveAnswer {
  blocked_reason?: string;
  blocked_by?: string;
  outcome?: WorkOutcome;
  /** Goes into the discussion. */
  note?: string;
}

const itemOf = (x: WorkItem): PickItem => ({
  id: x.id, name: x.title, words: x.reference, icon: SquareCheck,
  detail: [x.reference, stateOf(x.state).title, x.due && nearDay(x.due)].filter(Boolean).join(" · "),
});

/** The open work items of the same project. */
const useOthers = (item: WorkItem) => useMemo((): PickSource => ({
  word: ["work item", "work items"],
  placeholder: "Search work items",
  search: async (text, signal) => {
    const found = await findWork(item.project, text, signal);
    return { items: found.items.filter((x) => x.id !== item.id).map(itemOf), total: Math.max(0, found.total - 1) };
  },
}), [item.project, item.id]);

const FIRST = { title: "Reason for blocking", no: "Cancel", act: "Move to Blocked", goes: "will be moved to" };
const NOW = { title: "Change reason", no: "Cancel", act: "Save", goes: "is in" };

/** What an item waits for: a sentence, or another item. */
export function BlockedSheet({ item, busy, failure, onAnswer }: { item: WorkItem; busy?: boolean; failure?: string; onAnswer: (answer: MoveAnswer | null) => void }) {
  const { blocked_by: first, blocked_reason: reason = "" } = item;
  const was = first?.id ?? null;
  const words = item.state === "blocked" ? NOW : FIRST;
  const [by, setBy] = useState<"why" | "item">(first ? "item" : "why");
  const [why, setWhy] = useState(reason);
  const [other, setOther] = useState(was);
  const source = useOthers(item);
  const known = first ? [{ id: first.id, name: first.title, detail: first.reference, icon: SquareCheck }] : [];
  return (
    <Sheet
      open
      kind="small"
      title={words.title}
      dirty={why !== reason || other !== was}
      busy={busy}
      onClose={() => onAnswer(null)}
      onSubmit={() => onAnswer(by === "why" ? { blocked_reason: why.trim() } : { blocked_by: other! })}
      failure={failure && <Note tone="error" title="Your change could not be saved">{failure}</Note>}
      footer={<SheetButtons busy={busy} no={words.no} onClose={() => onAnswer(null)}>{words.act}</SheetButtons>}
    >
      <p className="text-muted-foreground wrap-anywhere">“{short(item.title)}” {words.goes} Blocked. The reason is visible to everyone on the project.</p>
      <RadioField
        label="Blocked by"
        value={by}
        onChange={setBy}
        options={[{ value: "why", label: "A reason" }, { value: "item", label: "Another work item" }]}
        under={{
          why: <TextAreaField label="Reason" required missing="Enter a reason." max={REASON_MAX} rows={3} value={why} onChange={setWhy} />,
          item: <PickOneField label="Work item" required missing="Select a work item." source={source} known={known} value={other} onChange={setOther} />,
        }}
      />
    </Sheet>
  );
}

/** How it ended. */
export function ClosedSheet({ item, onAnswer }: { item: WorkItem; onAnswer: (answer: MoveAnswer | null) => void }) {
  const [outcome, setOutcome] = useState<WorkOutcome>("done");
  const [note, setNote] = useState("");
  return (
    <Sheet
      open
      kind="small"
      title="Close work item"
      dirty={note.trim() !== ""}
      onClose={() => onAnswer(null)}
      onSubmit={() => onAnswer({ outcome, note: note.trim() })}
      footer={<SheetButtons no="Cancel" onClose={() => onAnswer(null)}>Move to Closed</SheetButtons>}
    >
      <p className="text-muted-foreground wrap-anywhere">“{short(item.title)}” will be moved to Closed.</p>
      <RadioField label="Outcome" value={outcome} onChange={setOutcome} options={[{ value: "done", label: "Done", help: "The work is finished." }, { value: "dropped", label: "Dropped", help: "The work is no longer needed." }]} />
      <TextAreaField label="Note" help={`${outcome === "dropped" ? "Enter a reason. " : ""}Your note is added to the discussion.`} max={NOTE_MAX} rows={2} value={note} onChange={setNote} />
    </Sheet>
  );
}
