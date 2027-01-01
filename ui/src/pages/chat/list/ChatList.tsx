import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { Bell, MessagesSquare, Plus } from "lucide-react";

import type { Chat } from "@/api/portal/chatTypes";
import { CHATS, useChats } from "@/api/portal/hooks/chats";
import { useNames } from "@/api/portal/hooks/names";
import { findProjects } from "@/api/portal/hooks/projectList";
import { Button, IconButton } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { chatsNamed, emptyChat, isNew, sectionsOf, withOpen } from "@/lib/chat/list";
import { otherOf } from "@/lib/chat/words";
import { scanMentions } from "@/lib/mentions";
import { useDebounced } from "@/lib/useDebounced";
import type { Navigate } from "../address";
import { FoundMessages, Heading, WriteTo } from "./Found";
import { Row } from "./Row";

interface ChatListProps {
  /** The chat that is open. */
  open?: Chat;
  openId: string;
  onNew: () => void;
  onNavigate: Navigate;
}

const SETTINGS = "/settings#emails";

/** The open chat stays under New for as long as it is open, when it was new. */
function useStays(open?: Chat): string | undefined {
  const kept = useRef<{ id?: string; was: boolean }>({ was: false });
  const now = open !== undefined && isNew(open);
  if (kept.current.id !== open?.id) kept.current = { id: open?.id, was: now };
  else if (now) kept.current.was = true;
  return kept.current.was ? kept.current.id : undefined;
}

/** The projects with these words in their name, whose chat nobody wrote in yet. */
function useProjectsNamed(q: string, chats: Chat[]): Chat[] {
  const { data } = useQuery({ queryKey: [...CHATS, "projects", q], queryFn: ({ signal }) => findProjects(q, signal), enabled: q !== "", retry: false, staleTime: 30_000 });
  const known = new Set(chats.map((c) => c.id));
  return q === "" ? [] : (data?.items ?? []).filter((p) => p.role !== "" && !known.has(p.id)).map(emptyChat);
}

/** Every chat of the reader, and finding one, somebody to write to, or a message. */
export function ChatList({ open, openId, onNew, onNavigate }: ChatListProps) {
  const { data, isError, refetch } = useChats();
  const [typed, setTyped] = useState("");
  const q = useDebounced(typed.trim(), 200);
  const write = data?.direct.on ? onNew : undefined;
  const chats = useMemo(() => withOpen(data?.chats, open), [data, open]);
  return (
    <nav aria-label="Chats" className="flex min-h-0 min-w-0 flex-col bg-card md:border-r">
      <div className="flex min-h-14 shrink-0 items-center gap-1 border-b py-2 pr-2 pl-3">
        <h1 className="flex-1 text-base font-semibold">Chat</h1>
        <IconButton label="Notification settings" onClick={() => onNavigate(SETTINGS)}><Bell aria-hidden /></IconButton>
        {write && <IconButton label="New message" onClick={write}><Plus aria-hidden /></IconButton>}
      </div>
      <Find value={typed} onChange={setTyped} />
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-1.5 pb-2.5">
        {chats
          ? <Listed q={q} chats={chats} open={open} openId={openId} onNew={write} onNavigate={onNavigate} />
          : <NoList failed={isError} onRetry={() => void refetch()} />}
        {data && !write && !q && <NoDirect why={data.direct.why} />}
      </div>
    </nav>
  );
}

const NoList = ({ failed, onRetry }: { failed: boolean; onRetry: () => void }) => <div className="p-2">{failed ? <NotLoaded small what="Your chats" onRetry={onRetry} /> : <Loading />}</div>;

function Find({ value, onChange }: { value: string; onChange: (to: string) => void }) {
  const clear = (e: KeyboardEvent) => {
    if (e.key !== "Escape" || value === "") return;
    e.preventDefault();
    onChange("");
  };
  return <div className="shrink-0 px-2.5 pt-2 pb-1"><Input type="search" aria-label="Find people, projects or messages" placeholder="Find people or messages" value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={clear} /></div>;
}

interface ListedProps {
  chats: Chat[];
  openId: string;
  onNavigate: Navigate;
}

function Listed({ q, open, onNew, ...all }: ListedProps & { q: string; open?: Chat; onNew?: () => void }) {
  const stays = useStays(open);
  if (q) return <Results {...all} q={q} direct={onNew !== undefined} />;
  return all.chats.length === 0 ? <NoChats onNew={onNew} /> : <Sections {...all} stays={stays} />;
}

const NoChats = ({ onNew }: { onNew?: () => void }) => (
  <div className="p-2">
    <Say small icon={MessagesSquare} title="No chats yet" actions={onNew && <Button type="button" onClick={onNew}><Plus aria-hidden />New message</Button>}>
      Every project you join has a chat. Find it by the name of the project.{onNew && " You can also write to one person or a few."}
    </Say>
  </div>
);

function Sections({ stays, ...all }: ListedProps & { stays?: string }) {
  const { fresh, projects, people } = sectionsOf(all.chats, stays);
  return (
    <>
      <Section {...all} name="New" chats={fresh} />
      <Section {...all} name="Projects" chats={projects} />
      <Section {...all} name="People" chats={people} />
    </>
  );
}

/** Why nobody can be written to by themselves. */
const NoDirect = ({ why }: { why?: string }) => (
  <section aria-label="People">
    <Heading>People</Heading>
    <p className="px-2 text-muted-foreground">{why || "Chats between people are turned off here."}</p>
  </section>
);

const FIRST = 25;

function Section({ name, chats, openId, find, onNavigate }: ListedProps & { name: string; find?: string }) {
  const id = useId();
  const [all, setAll] = useState(false);
  // The open chat is never behind the button.
  const open = chats.findIndex((c) => c.id === openId);
  const shown = all ? chats : chats.slice(0, Math.max(FIRST, open + 1));
  const names = useNames(shown.flatMap((c) => scanMentions(c.last?.text ?? "").map((m) => m.email)));
  if (chats.length === 0) return null;
  return (
    <section aria-labelledby={id}>
      <Heading id={id}>{name}</Heading>
      <ul>{shown.map((c) => <Row key={c.id} chat={c} open={c.id === openId} find={find} names={names} onNavigate={onNavigate} />)}</ul>
      {shown.length < chats.length && <Button type="button" variant="link" size="sm" className="px-2" onClick={() => setAll(true)}>Show all {chats.length}</Button>}
    </section>
  );
}

function Results({ q, chats, openId, direct, onNavigate }: ListedProps & { q: string; direct: boolean }) {
  const more = useProjectsNamed(q, chats);
  const named = chatsNamed(chats, q);
  const known = new Set(chats.flatMap((c) => otherOf(c)?.email.toLowerCase() ?? []));
  const box = useRef<HTMLDivElement>(null);
  // Another search starts at its top.
  useEffect(() => {
    if (box.current?.parentElement) box.current.parentElement.scrollTop = 0;
  }, [q]);
  return (
    <div ref={box}>
      <Section name="Projects" chats={[...named.filter((c) => c.kind === "project"), ...more]} openId={openId} find={q} onNavigate={onNavigate} />
      <Section name="People" chats={named.filter((c) => c.kind === "direct")} openId={openId} find={q} onNavigate={onNavigate} />
      {direct && <WriteTo q={q} known={known} onNavigate={onNavigate} />}
      <FoundMessages q={q} onNavigate={onNavigate} />
    </div>
  );
}
