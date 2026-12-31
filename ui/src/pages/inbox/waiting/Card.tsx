import { useRef } from "react";

import type { WaitingEntry, WaitingKind } from "@/api/portal/hooks/waiting";
import { When } from "@/components/ui/values";
import { HeldBy, HolderButtons } from "@/pages/approvals/Holder";
import { WAITING_KINDS, waitingFrom, waitingId, waitingName } from "@/lib/waiting";
import { FeedbackRow, MentionRow, ValidationRow } from "./ConversationRows";
import { Outcome } from "./parts";
import { AccessRow, ApprovalRow } from "./RequestRows";
import { useCursorHome, type Done, type RowProps } from "./useAnswer";

const ROWS: Record<WaitingKind, React.ComponentType<RowProps>> = {
  approval: ApprovalRow, access_request: AccessRow, feedback: FeedbackRow, mention: MentionRow, validation: ValidationRow,
};

export interface CardProps {
  entry: WaitingEntry;
  done?: Done;
  nameOf: (email: string) => string;
  /** What became of the row, or null once that was taken back. */
  onDone: (id: string, done: Done | null) => void;
  onHold: (id: string, holds: boolean) => void;
  onRemove: (id: string) => void;
  onConversation: (id: string) => void;
  onNavigate: (path: string) => void;
}

/** One thing that waits for the reader: what it is, who wants it, and the buttons that finish it here. */
export function Card({ entry, done, nameOf, onDone, onHold, onRemove, onConversation, onNavigate }: CardProps) {
  const title = useRef<HTMLHeadingElement>(null);
  const id = waitingId(entry);
  const kind = WAITING_KINDS[entry.kind];
  const who = nameOf(waitingFrom(entry)) || "Someone";
  const Row = ROWS[entry.kind];
  const on = entry.waits_on;
  useCursorHome(title, done);
  return (
    <li id={id} aria-label={`${kind.one}: ${waitingName(entry)}`} className="grid grid-cols-[minmax(0,1fr)] gap-1.5 rounded-lg border bg-card px-3.5 py-3 scroll-mt-20">
      <div className="flex items-center gap-1.5 text-soft-foreground">
        <kind.icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1">{kind.one}</span>
        <When at={entry.since} className="shrink-0 text-xs text-muted-foreground" />
      </div>
      <h2 ref={title} tabIndex={-1} className="line-clamp-3 text-base font-semibold wrap-anywhere outline-none"><bdi>{waitingName(entry)}</bdi></h2>
      {done
        ? <Outcome done={done} onBack={() => onDone(id, null)} onRemove={() => onRemove(id)} />
        : <>{on && <HeldBy on={on} nameOf={nameOf} />}<Row {...{ entry, who, nameOf, title, onConversation, onNavigate }} holder={on && <HolderButtons of={entry} on={on} nameOf={nameOf} />} first={who.includes("@") ? who : who.split(" ")[0]!} onDone={(d) => onDone(id, d)} onHold={(holds) => onHold(id, holds)} /></>}
    </li>
  );
}
