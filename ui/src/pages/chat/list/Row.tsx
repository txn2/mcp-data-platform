import { BellOff, Pencil } from "lucide-react";

import type { Chat } from "@/api/portal/chatTypes";
import { Marked } from "@/components/patterns/Marked";
import { openHere } from "@/components/ui/list-name";
import { draftIn } from "@/lib/chat/drafts";
import { isNew } from "@/lib/chat/list";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { toChat, type Navigate } from "../address";
import { ChatPicture } from "../ChatPicture";

export const ROW = "flex min-h-11 w-full min-w-0 items-center gap-1.75 rounded-sm px-2 text-left outline-none hover:bg-accent focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring md:min-h-7.25";

interface RowProps {
  chat: Chat;
  /** It is the one that is open. */
  open: boolean;
  /** How many of the projects it is in are above it. */
  depth?: number;
  /** What tells it from another of the same name. */
  hint?: string;
  find?: string;
  onNavigate: Navigate;
}

const lookOf = (open: boolean, fresh: boolean) => (open ? "bg-selected font-semibold text-foreground hover:bg-selected" : fresh ? "font-semibold text-foreground" : "text-soft-foreground");

/** A channel or a chat with people in the list: its name, and how much is new. */
export function Row({ chat: c, open, depth = 0, hint, find = "", onNavigate }: RowProps) {
  const fresh = isNew(c);
  const to = toChat(c.id);
  return (
    <li style={{ marginLeft: depth * 16 }}>
      <a href={inBase(to)} aria-current={open || undefined} data-new={(fresh && !open) || undefined} title={c.name} onClick={openHere(() => onNavigate(to))} className={cn(ROW, lookOf(open, fresh))}>
        <ChatPicture chat={c} size="small" />
        <span className="min-w-0 flex-1 truncate"><bdi>{find ? <Marked text={c.name} find={find} /> : c.name}</bdi>{hint && <span className="ml-1.75 text-xs font-normal text-muted-foreground">{hint}</span>}</span>
        <Signs chat={c} open={open} />
      </a>
    </li>
  );
}

/** What is not sent in it, that it is silent, and how much is new. */
function Signs({ chat: { id, level, unread }, open }: Pick<RowProps, "chat" | "open">) {
  const silent = level === "none";
  return (
    <>
      {!open && draftIn(id) && <Pencil aria-label="Not sent yet" role="img" className="size-3.5 shrink-0 text-muted-foreground" />}
      {silent && <BellOff aria-label="No alerts" role="img" className="size-3.5 shrink-0 text-muted-foreground" />}
      {unread > 0 && <Unread count={unread} quiet={silent} />}
    </>
  );
}

const MOST = 99;

const Unread = ({ count, quiet }: { count: number; quiet: boolean }) => (
  <span className={cn("min-w-4.5 shrink-0 rounded-full px-1.25 text-center text-[length:11px] leading-4.5 font-semibold tabular-nums", quiet ? "bg-muted text-soft-foreground" : "bg-primary text-primary-foreground")}>
    <span aria-hidden>{count > MOST ? `${MOST}+` : count}</span><span className="sr-only"> {plural(count, "new message")}</span>
  </span>
);
