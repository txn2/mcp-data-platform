import { BellOff } from "lucide-react";

import type { Chat } from "@/api/portal/chatTypes";
import { Marked } from "@/components/patterns/Marked";
import { openHere } from "@/components/ui/list-name";
import { draftIn } from "@/lib/chat/drafts";
import { isNew } from "@/lib/chat/list";
import { plainText, sayLast, sayRowTime } from "@/lib/chat/words";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { toChat, type Navigate } from "../address";
import { ChatPicture } from "../ChatPicture";

export const ROW = "flex min-h-14 w-full min-w-0 items-center gap-2.25 rounded-sm px-2 py-1.5 text-left outline-none hover:bg-accent focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring md:min-h-11.5";

interface RowProps {
  chat: Chat;
  /** It is the one that is open. */
  open: boolean;
  find?: string;
  /** Of the people that the last messages name. */
  names: Record<string, string>;
  onNavigate: Navigate;
}

/** One chat in the list: whose it is, what was said last, and how much is new. */
export function Row({ chat: c, open, find = "", names, onNavigate }: RowProps) {
  const fresh = isNew(c);
  const to = toChat(c.id);
  return (
    <li>
      <a href={inBase(to)} aria-current={open || undefined} onClick={openHere(() => onNavigate(to))} className={cn(ROW, open && "bg-selected hover:bg-selected")}>
        <ChatPicture chat={c} />
        <span className="grid min-w-0 flex-1">
          <span className={cn("truncate", fresh && "font-semibold")}><bdi>{find ? <Marked text={c.name} find={find} /> : c.name}</bdi></span>
          <span className={cn("truncate text-xs", fresh ? "text-foreground" : "text-muted-foreground")}><Latest chat={c} open={open} names={names} /></span>
        </span>
        <span className="grid shrink-0 justify-items-end gap-0.5 text-xs text-muted-foreground">
          {c.last && <time dateTime={c.last.at}>{sayRowTime(new Date(c.last.at))}</time>}
          <span className="flex items-center gap-1 empty:hidden">
            {c.level === "none" && <BellOff aria-label="No alerts" role="img" className="size-3.5" />}
            {c.unread > 0 && <Unread count={c.unread} quiet={c.level === "none"} />}
          </span>
        </span>
      </a>
    </li>
  );
}

/** What the reader began to write in another chat, or else its last message. */
function Latest({ chat: c, open, names }: Pick<RowProps, "chat" | "open" | "names">) {
  const draft = open ? "" : draftIn(c.id);
  if (draft) return <><b className="font-medium text-foreground">Not sent:</b> {plainText(draft, names)}</>;
  return sayLast(c, names);
}

const MOST = 99;

const Unread = ({ count, quiet }: { count: number; quiet: boolean }) => (
  <span className={cn("min-w-4.5 rounded-full px-1.25 text-center text-[length:11px] leading-4.5 font-semibold tabular-nums", quiet ? "bg-muted text-soft-foreground" : "bg-primary text-primary-foreground")}>
    <span aria-hidden>{count > MOST ? `${MOST}+` : count}</span><span className="sr-only">{plural(count, "new message")}</span>
  </span>
);
