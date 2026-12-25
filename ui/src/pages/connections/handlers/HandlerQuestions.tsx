import { useState, type ReactNode } from "react";

import type { ConnectionHandler } from "@/api/admin/hooks/connectionHandlers";
import type { NewerVersion } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { SavedSince, sayNewer, useIsShown } from "@/pages/automations/parts/SavedSince";
import type { Question } from "./HandlerRow";
import type { HandlerDoing } from "./useDoing";
import { automationName, HANDLER_KINDS, isOnOthers, versionsOf } from "./words";

interface Asked {
  title: string;
  text: ReactNode;
  confirm: string;
  destructive: boolean;
  onConfirm: () => void;
}

const others = (h: ConnectionHandler) => isOnOthers(h) && <p>It works on all connections with a name like “{h.connection}”, not only on this one.</p>;

/** Asks before a handler is turned off or deleted, or a version runs with the reader's rights. */
export function HandlerQuestion({ handler: h, question, doing, onClose }: { handler: ConnectionHandler; question: Exclude<Question, "change">; doing: HandlerDoing; onClose: () => void }) {
  const words = HANDLER_KINDS[h.kind];
  const [newer, setNewer] = useState<NewerVersion | null>(null);
  const shown = useIsShown(h.script_id, newer);
  const newest = newer?.latest_version ?? versionsOf(h).newest;
  const asked: Record<typeof question, () => Asked> = {
    off: () => ({ title: `Turn off this ${words.one}?`, confirm: "Turn off", destructive: h.kind !== "watch", text: <><p>{words.off}</p>{others(h)}</>, onConfirm: () => { doing.turn(h, false); onClose(); } }),
    delete: () => ({
      title: `Delete this ${words.one}?`, confirm: "Delete", destructive: true, onConfirm: () => doing.remove(h, onClose),
      text: <><p>{words.deleted} The automation stays, and so do the records of the calls.{h.kind !== "watch" && " The list of its failures is deleted."}</p>{others(h)}</>,
    }),
    approve: () => ({
      title: `Approve version ${sayCount(newest)}?`, confirm: newer ? `Approve version ${sayCount(newest)}` : "Approve", destructive: false, onConfirm: () => doing.approve(h, newest, { then: onClose, onNewer: setNewer }),
      text: <div className="grid gap-2">{newer && <div className="grid gap-2"><div role="alert"><Note tone="warn">{sayNewer(newer)}</Note></div><SavedSince id={h.script_id} newer={newer} /></div>}<p><b>It then runs with your rights,</b> for the calls of other people too. This counts for all handlers of this automation that work on calls, also on other connections.</p></div>,
    }),
  };
  const { title, text, confirm, destructive, onConfirm } = asked[question]();
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={title}
      confirmLabel={confirm}
      cancelLabel="Cancel"
      destructive={destructive}
      loading={doing.busy === h.handler}
      checking={!shown}
      description={<><p className="font-semibold wrap-anywhere">{automationName(h)}</p>{text}</>}
      onConfirm={onConfirm}
    />
  );
}
