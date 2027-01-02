import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { Bell, Plus } from "lucide-react";

import type { Chat } from "@/api/portal/chatTypes";
import { useChats } from "@/api/portal/hooks/chats";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { channelsOf, chatsNamed, directOf, type Channel } from "@/lib/chat/list";
import { otherOf } from "@/lib/chat/words";
import { useDebounced } from "@/lib/useDebounced";
import { toChat, type Navigate } from "../address";
import { FoundMessages, Heading, WriteTo } from "./Found";
import { MoreNew } from "./MoreNew";
import { Row } from "./Row";

interface ChatListProps {
  /** The chat that is open. */
  open?: Chat;
  openId: string;
  onNew: () => void;
  onNavigate: Navigate;
}

const SETTINGS = "/settings#emails";

/** The channels of the reader and their direct messages, and finding one, somebody to write to, or a message. */
export function ChatList({ open, openId, onNew, onNavigate }: ChatListProps) {
  const { data, isError, refetch } = useChats();
  const [typed, setTyped] = useState("");
  const q = useDebounced(typed.trim(), 200);
  const box = useRef<HTMLDivElement>(null);
  // Another search starts at its top.
  useEffect(() => {
    if (q && box.current) box.current.scrollTop = 0;
  }, [q]);
  const all = { openId, onNavigate };
  // The list is there again once a channel or a person is chosen. The messages that were found stay, for the next one.
  const choose: Navigate = (to, how) => {
    setTyped("");
    onNavigate(to, how);
  };
  const first = () => {
    const [chat] = data ? foundIn(data.chats, typed) : [];
    if (chat) choose(toChat(chat.id));
  };
  return (
    <nav aria-label="Chats" className="relative flex min-h-0 min-w-0 flex-col bg-card md:border-r">
      <div className="flex min-h-14 shrink-0 items-center gap-1 py-2 pr-2 pl-4">
        <h1 className="flex-1 text-base font-semibold">Chat</h1>
        <IconButton label="Notification settings" onClick={() => onNavigate(SETTINGS)}><Bell aria-hidden /></IconButton>
      </div>
      <Find value={typed} onChange={setTyped} onEnter={first} />
      <div ref={box} className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pb-2.5">
        {!data && <div className="p-2">{isError ? <NotLoaded small what="Your chats" onRetry={() => void refetch()} /> : <Loading />}</div>}
        {data && (q
          ? <Results {...all} onChoose={choose} q={q} chats={data.chats} direct={data.direct.on} />
          : <Sections {...all} chats={data.chats} open={open} direct={data.direct} onNew={onNew} />)}
      </div>
      {data && !q && <MoreNew box={box} chats={data.chats} />}
    </nav>
  );
}

function Find({ value, onChange, onEnter }: { value: string; onChange: (to: string) => void; onEnter: () => void }) {
  const press = (e: KeyboardEvent) => {
    if (value.trim() === "" || e.nativeEvent.isComposing || e.key !== "Escape" && e.key !== "Enter") return;
    e.preventDefault();
    if (e.key === "Enter") onEnter();
    else onChange("");
  };
  const label = "Find a channel, person or message";
  return <SearchInput type="search" className="mx-2.5 mb-0.5 shrink-0" aria-label={label} placeholder={label} value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={press} />;
}

interface ListedProps {
  chats: Chat[];
  openId: string;
  onNavigate: Navigate;
}

function Section({ name, end, children }: { name: string; end?: ReactNode; children: ReactNode }) {
  const id = useId();
  return <section aria-labelledby={id}><Heading id={id} end={end}>{name}</Heading>{children}</section>;
}

interface SectionsProps extends ListedProps {
  open?: Chat;
  direct: { on: boolean; why?: string };
  onNew: () => void;
}

function Sections({ chats, open, direct, onNew, ...on }: SectionsProps) {
  const channels = useMemo(() => channelsOf(chats), [chats]);
  return (
    <>
      <Section name="Channels">
        <ul>{channels.map(({ chat, depth, apart }) => <Row key={chat.id} chat={chat} depth={depth} hint={apart} open={chat.id === on.openId} onNavigate={on.onNavigate} />)}</ul>
        {!channels.some((c) => c.chat.kind === "project") && <p className="px-2 py-1 text-muted-foreground">You are not on a project yet. Each project you join shows up here.</p>}
      </Section>
      <Section name="Direct messages" end={direct.on && <IconButton label="New message" className="-my-2 -mr-1.5" onClick={onNew}><Plus aria-hidden /></IconButton>}>
        {!direct.on && <p className="px-2 text-muted-foreground">{direct.why || "Chats between people are turned off here."}</p>}
        <People {...on} chats={directOf(chats, open)} />
      </Section>
    </>
  );
}

const FIRST = 25;

/** The chats with people, the latest first, and all of them when asked. */
function People({ chats, openId, find, onNavigate }: ListedProps & { find?: string }) {
  const [all, setAll] = useState(false);
  // The open chat is never behind the button.
  const open = chats.findIndex((c) => c.id === openId);
  const shown = all ? chats : chats.slice(0, Math.max(FIRST, open + 1));
  return (
    <>
      <ul>{shown.map((c) => <Row key={c.id} chat={c} open={c.id === openId} find={find} onNavigate={onNavigate} />)}</ul>
      {shown.length < chats.length && <Button type="button" variant="link" size="sm" className="px-2" onClick={() => setAll(true)}>Show all {chats.length}</Button>}
    </>
  );
}

/** Where a channel that was found is: the project it is in, and what tells it from another there of the same name. */
function whereIs({ chat: { project }, apart }: Channel): string | undefined {
  const above = project?.in?.[project.in.length - 1];
  return above ? `in ${above}${apart ? `, ${apart}` : ""}` : apart;
}

/** The channels and then the chats with people that a search names, as they are listed. */
function foundIn(chats: Chat[], q: string): Chat[] {
  const named = new Set(chatsNamed(chats, q).map((c) => c.id));
  return [...channelsOf(chats).map((c) => c.chat), ...directOf(chats)].filter((c) => named.has(c.id));
}

function Results({ q, chats, direct, openId, onChoose, onNavigate }: ListedProps & { q: string; direct: boolean; onChoose: Navigate }) {
  const on = { openId, onNavigate: onChoose };
  const found = foundIn(chats, q);
  const channels = channelsOf(chats).filter((c) => found.includes(c.chat));
  const people = found.filter((c) => c.kind === "direct");
  const known = new Set(chats.flatMap((c) => otherOf(c)?.email.toLowerCase() ?? []));
  return (
    <>
      {channels.length > 0 && <Section name="Channels"><ul>{channels.map((c) => <Row key={c.chat.id} chat={c.chat} hint={whereIs(c)} open={c.chat.id === on.openId} find={q} onNavigate={on.onNavigate} />)}</ul></Section>}
      {people.length > 0 && <Section name="Direct messages"><People {...on} chats={people} find={q} /></Section>}
      {direct && <WriteTo q={q} known={known} onNavigate={on.onNavigate} />}
      <FoundMessages q={q} onNavigate={onNavigate} />
    </>
  );
}
