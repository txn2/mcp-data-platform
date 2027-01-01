import type { ReactNode } from "react";

import type { ChatHit } from "@/api/portal/chatTypes";
import { SHORTEST_SEARCH, useChatSearch, useStartChat } from "@/api/portal/hooks/chats";
import { useDirectoryUsers } from "@/api/portal/hooks";
import { useNames } from "@/api/portal/hooks/names";
import type { DirectoryUser } from "@/api/portal/types";
import { Marked } from "@/components/patterns/Marked";
import { openHere } from "@/components/ui/list-name";
import { Button } from "@/components/ui/button";
import { NotLoaded } from "@/components/ui/say";
import { PersonPicture } from "@/components/ui/values";
import { otherOf, plainText, sayRowTime } from "@/lib/chat/words";
import { whyNot } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { scanMentions } from "@/lib/mentions";
import { sayPerson } from "@/lib/person";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/stores/auth";
import { opened, toChat, type Navigate } from "../address";
import { ROW } from "./Row";

interface PartProps {
  q: string;
  onNavigate: Navigate;
}

const FEW_PEOPLE = 5;
const FEW_MESSAGES = 8;

export function Heading({ id, end, children }: { id?: string; end?: ReactNode; children: ReactNode }) {
  return <h3 id={id} className="mx-2 mt-2.5 mb-1 flex items-center justify-between gap-2 text-xs font-semibold text-muted-foreground">{children}{end && <span className="font-normal">{end}</span>}</h3>;
}

/** People who can be written to, and have no chat with the reader yet. */
export function WriteTo({ q, known, onNavigate }: PartProps & { /** The addresses of those who have one. */ known: Set<string> }) {
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const { data } = useDirectoryUsers(q, q !== "", { limit: 50, confirmedOnly: true });
  const start = useStartChat();
  const people = (data?.users ?? []).filter((u) => !u.external && u.email.toLowerCase() !== me && !known.has(u.email.toLowerCase()));
  if (people.length === 0) return null;
  const more = people.length - FEW_PEOPLE;
  const write = (u: DirectoryUser) => start.mutate([u.email], { onSuccess: (c) => onNavigate(toChat(c.id)), onError: (e) => toast({ text: `The chat could not be opened: ${whyNot(e)}` }) });
  return (
    <section aria-label="Write to">
      <Heading>Write to</Heading>
      <ul>
        {people.slice(0, FEW_PEOPLE).map((u) => {
          const name = sayPerson([u.first_name, u.last_name].filter(Boolean).join(" "), u.email);
          return (
            <li key={u.email}>
              <Button type="button" variant="ghost" className={cn(ROW, "h-auto justify-start font-normal whitespace-normal")} disabled={start.isPending} onClick={() => write(u)}>
                <PersonPicture name={name} email={u.email} size="large" />
                <span className="grid min-w-0"><span className="truncate"><bdi><Marked text={name} find={q} /></bdi></span>{name !== u.email && <span className="truncate text-xs text-muted-foreground">{u.email}</span>}</span>
              </Button>
            </li>
          );
        })}
      </ul>
      {more > 0 && <p className="px-2 text-muted-foreground">{more} more. Type more of the name.</p>}
    </section>
  );
}

/** The messages that hold the words. */
export function FoundMessages({ q, onNavigate }: PartProps) {
  const { data, isError, error, refetch } = useChatSearch(q);
  const hits = (data?.messages ?? []).slice(0, FEW_MESSAGES);
  const names = useNames(hits.flatMap((h) => scanMentions(h.excerpt).map((m) => m.email)));
  if ([...q].length < SHORTEST_SEARCH) return null;
  return (
    <section aria-label="Messages">
      <Heading end={data && sayPart(data)}>Messages</Heading>
      {isError && <div className="px-2"><NotLoaded small what="The messages" still={(error as { status?: number }).status === 400 ? whyNot(error) : undefined} onRetry={() => void refetch()} /></div>}
      <p role="status" className="px-2 text-muted-foreground empty:hidden">{data?.messages.length === 0 && `No message holds “${q}”.`}</p>
      <ul>{hits.map((h) => <Hit key={h.message.id} hit={h} q={q} names={names} onNavigate={onNavigate} />)}</ul>
    </section>
  );
}

/** How many of them are shown, when not all are. */
const sayPart = ({ messages: { length: all }, more }: { messages: ChatHit[]; more: boolean }) =>
  all > FEW_MESSAGES && `latest ${FEW_MESSAGES} of ${more ? `more than ${all}` : all}`;

function Hit({ hit: { chat, message: m, excerpt }, q, names, onNavigate }: { hit: ChatHit; names: Record<string, string> } & PartProps) {
  const to = opened(toChat(chat.id), { thread: m.reply_to, message: m.id });
  // With one person the chat has the name of whoever wrote, unless it was the reader.
  const where = otherOf(chat) ? m.mine && "to" : "in";
  return (
    <li>
      <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className={ROW}>
        <PersonPicture name={m.by.name} email={m.by.email} size="large" />
        <span className="grid min-w-0 flex-1">
          <span className="truncate"><bdi>{m.by.name}</bdi> {where && <span className="text-muted-foreground">{where} <bdi>{chat.name}</bdi></span>}</span>
          <span className="line-clamp-2 text-xs text-muted-foreground wrap-anywhere"><Marked text={plainText(excerpt, names)} find={q} /></span>
        </span>
        <time dateTime={m.at} className="shrink-0 text-xs text-muted-foreground">{sayRowTime(new Date(m.at))}</time>
      </a>
    </li>
  );
}
