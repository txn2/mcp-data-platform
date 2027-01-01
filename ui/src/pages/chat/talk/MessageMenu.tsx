import { useState } from "react";
import { Copy, Link, Mail, MessageSquarePlus, MessageSquareText, Pencil, Quote, SmilePlus, Trash2 } from "lucide-react";

import type { ChatMessage } from "@/api/portal/chatTypes";
import { useDeleteMessage } from "@/api/portal/hooks/chatTalk";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { sayReplies } from "@/lib/chat/words";
import { copyText } from "@/lib/copyLink";
import { whyNot } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { opened, toChat } from "../address";
import { useChatPlace, type ChatPlaceValue } from "../place";

export interface MenuProps {
  message: ChatMessage;
  /** It is in an open thread, so nothing starts one from it. */
  inThread?: boolean;
  onReact: () => void;
  onQuote?: (text: string) => void;
  onChange: () => void;
  tabIndex?: number;
}

const present = (all: (Action | false | undefined)[]) => all.filter((a): a is Action => Boolean(a));

/** The address of a message, which opens for whoever can open the chat. */
const linkTo = ({ chat, id, reply_to }: ChatMessage) => new URL(inBase(opened(toChat(chat), { thread: reply_to, message: id })), window.location.href).href;

function usesOf({ message: m, onQuote }: MenuProps, { chat }: ChatPlaceValue): Action[] {
  return present([
    m.text !== "" && onQuote && chat.can.write && { id: "quote", label: "Quote", icon: Quote, onSelect: () => onQuote(m.text) },
    { id: "link", label: "Copy link", icon: Link, onSelect: () => copyText(linkTo(m), "The link", "Link copied. It opens only for people in this chat.") },
    m.text !== "" && { id: "text", label: "Copy text", icon: Copy, onSelect: () => copyText(m.text, "The text", "Text copied") },
  ]);
}

/** On a phone there is no room for these beside the name. */
function answersOf({ inThread, message, onReact }: MenuProps, { chat, phone, onThread }: ChatPlaceValue): Action[] {
  if (!phone || !chat.can.write) return [];
  return present([
    { id: "react", label: "React", icon: SmilePlus, onSelect: onReact },
    !inThread && { id: "thread", label: "Reply in a thread", icon: MessageSquareText, onSelect: () => onThread(message.id) },
  ]);
}

const laterOf = ({ inThread, message }: MenuProps, { onUnread, onTopic }: ChatPlaceValue): Action[] =>
  inThread
    ? []
    : present([
        { id: "unread", label: "Mark as new from here", icon: Mail, onSelect: () => onUnread(message) },
        onTopic && { id: "topic", label: "Make a topic of it…", hint: "For a question for later", icon: MessageSquarePlus, onSelect: () => onTopic(message) },
      ]);

/** What can be done with a message, behind three dots. */
export function MessageMenu(props: MenuProps) {
  const [deleting, setDeleting] = useState(false);
  const { message: m, tabIndex, onChange } = props;
  const place = useChatPlace();
  const { chat, offline } = place;
  const online = (act: () => void) => () => (offline ? toast({ text: "There is no connection. Try again when it is back." }) : act());
  return (
    <>
      <ActionMenu
        label="More for this message"
        size="icon-sm"
        tabIndex={tabIndex}
        groups={[answersOf(props, place), usesOf(props, place), laterOf(props, place), present([m.mine && chat.can.write && { id: "change", label: "Change", icon: Pencil, onSelect: online(onChange) }])]}
        destructive={present([(m.mine || chat.can.moderate) && chat.can.write && { id: "delete", label: "Delete…", icon: Trash2, onSelect: online(() => setDeleting(true)) }])}
      />
      {deleting && <DeleteSheet message={m} onClose={() => setDeleting(false)} />}
    </>
  );
}

function DeleteSheet({ message: m, onClose }: { message: ChatMessage; onClose: () => void }) {
  const { me } = useChatPlace();
  const del = useDeleteMessage(me);
  const replies = m.thread?.count ?? 0;
  return (
    <Sheet
      open
      kind="small"
      title="Delete this message?"
      dirty={false}
      busy={del.isPending}
      onClose={onClose}
      failure={del.isError && `The message could not be deleted: ${whyNot(del.error)}`}
      footer={<><Button type="button" variant="outline" disabled={del.isPending} onClick={onClose}>Cancel</Button><Button type="button" variant="destructive" busy={del.isPending && "Deleting…"} onClick={() => del.mutate(m, { onSuccess: onClose })}>Delete it</Button></>}
    >
      {replies > 0 && <p>Its {sayReplies(replies).replace(/^1 /, "")} {replies === 1 ? "stays" : "stay"}.</p>}
      <p>Its text and files are gone for everyone in the chat. People who were alerted may have read it.</p>
    </Sheet>
  );
}
