import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { CircleCheck, CircleSlash, Link, Lock, LockOpen, Pencil, Pin, PinOff, Trash2 } from "lucide-react";

import { toastWithUndo, undoChange } from "@/api/changes";
import { refreshTopics, useChangeTopic, type TopicChange, type TopicPage } from "@/api/portal/hooks/projectTopics";
import type { ThreadEvent } from "@/api/portal/types";
import type { Action } from "@/components/ui/action-menu";
import { copyLink } from "@/lib/copyLink";
import { whyNot } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { actions } from "../../words";
import { toTopic } from "../topicWords";

/** A message a work item is made from. */
export interface Making {
  event: string;
  text: string;
}

type Change = (what: TopicChange, done: string, undone: string) => void;

/** What the menu of a topic changes. */
const changesOf = ({ pinned, closed, can: { pin, change: may } }: TopicPage, change: Change, onEdit: () => void): Action[] => actions(
  may && !closed && { id: "close", label: "Close topic", hint: "It can still be read, and gets no more replies", icon: Lock, onSelect: () => change({ closed: true }, "Topic closed", "Topic reopened") },
  may && closed && { id: "reopen", label: "Reopen topic", icon: LockOpen, onSelect: () => reopenBy(change) },
  pin && !pinned && { id: "pin", label: "Pin to the top of the list", icon: Pin, onSelect: () => change({ pinned: true }, "Topic pinned", "Topic unpinned") },
  pin && pinned && { id: "unpin", label: "Unpin", icon: PinOff, onSelect: () => change({ pinned: false }, "Topic unpinned", "Topic pinned again") },
  may && { id: "edit", label: "Edit title and tags…", icon: Pencil, onSelect: onEdit },
);

const reopenBy = (change: Change) => change({ closed: false }, "Topic reopened", "Topic closed again");

/** What can be done with a topic and with one of its replies. The server decides; this only leaves out what it would refuse. */
export function useTopicActions(project: string, t: TopicPage) {
  const [asking, setAsking] = useState<"edit" | "delete" | null>(null);
  const [making, setMaking] = useState<Making | null>(null);
  const qc = useQueryClient();
  const send = useChangeTopic(project, t.id);
  const change: Change = (what, done, undone) =>
    send.mutate(what, {
      onSuccess: ({ undo }) => toastWithUndo(done, undo && (() => undoChange(undo)), () => refreshTopics(qc, project), undone),
      onError: (e) => toast({ text: `The topic was not changed: ${whyNot(e)}` }),
    });
  const may = t.can.change;
  const edit = () => setAsking("edit");
  const groups: Action[][] = [
    changesOf(t, change, edit),
    [{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(toTopic(project, t.id))) }],
  ];
  return {
    asking,
    making,
    busy: send.isPending,
    reopen: () => reopenBy(change),
    edit,
    make: setMaking,
    done: () => { setAsking(null); setMaking(null); },
    groups,
    destructive: actions(may && { id: "delete", label: "Delete topic…", icon: Trash2, onSelect: () => setAsking("delete") }),
    /** What the menu of a reply has besides what every comment has. */
    ofReply: (e: ThreadEvent): Action[] => {
      if (!may || t.closed) return [];
      if (e.id === t.answer) return [{ id: "answer", label: "Remove as the answer", icon: CircleSlash, onSelect: () => change({ answer: null }, "The topic has no answer now", "Marked as the answer again") }];
      return [{ id: "answer", label: "Mark as the answer", hint: t.answer ? "In place of the one that is marked now" : "It is shown under the first message", icon: CircleCheck, onSelect: () => change({ answer: e.id }, "Marked as the answer", "The answer is as it was") }];
    },
  };
}

export type TopicActions = ReturnType<typeof useTopicActions>;
