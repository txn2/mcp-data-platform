import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";

import { authedFetch } from "@/api/authed";
import type { Chat, ChatMessage } from "@/api/portal/chatTypes";
import { useAnswers } from "@/api/portal/hooks/chatAnswers";
import { useTalk } from "@/api/portal/hooks/chatTalk";
import { useNames } from "@/api/portal/hooks/names";
import { saveDownload, useDownload } from "@/components/download/useDownload";
import { useWorkRefs } from "@/components/feedback/MentionTextarea";
import { useIsMobile } from "@/hooks/useIsMobile";
import { outbox } from "@/lib/chat/outbox";
import { withUnsent } from "@/lib/chat/shown";
import { useLooksHere } from "@/lib/live/front";
import { useOpenedFrom } from "@/lib/openedFrom";
import { useLatest } from "@/lib/useLatest";
import { useOnline } from "@/lib/useOnline";
import { useAuthStore } from "@/stores/auth";
import { besideOf, opened, type Navigate, type Place } from "./address";
import type { ChatPlaceValue } from "./place";
import { useFeedPlace } from "./talk/useFeedPlace";
import { useReading } from "./talk/useReading";

/** The one who is signed in, as the messages name them. */
function useMe() {
  const user = useAuthStore((s) => s.user);
  const email = user?.email ?? "";
  const name = useNames([email])[email.toLowerCase()];
  return useMemo(() => ({ email, name: name || email }), [email, name]);
}

const NOBODY: string[] = [];

/** Who reacted to the messages, since those come as addresses. */
function useReactors(messages: ChatMessage[] | undefined, chat: Chat): Record<string, string> {
  const asked = useMemo(() => [...new Set((messages ?? []).flatMap((m) => m.reactions.flatMap((r) => r.by)))], [messages]);
  const names = useNames(asked.length > 0 ? asked : NOBODY);
  const key = JSON.stringify(names);
  return useMemo(() => ({ ...Object.fromEntries(chat.people.map((p) => [p.email.toLowerCase(), p.name])), ...(JSON.parse(key) as Record<string, string>) }), [chat.people, key]);
}

/** The work items that a message in the chat of a project can name. */
function useProjectWork({ kind, id }: Chat) {
  const { key, project } = useWorkRefs(kind === "project" ? { type: "project", id } : { type: "standalone" }) ?? {};
  return useMemo(() => (key && project ? { key, project } : undefined), [key, project]);
}

const lastOfMine = (messages: ChatMessage[] = []) => [...messages].reverse().find((m) => m.mine && !m.deleted);

interface Beside {
  /** What was opened from the chat alone, which is one step back. */
  entered?: string;
  /** It is being closed, and this is its thread. */
  closes?: string;
}

/**
 * Opens and closes what is beside the chat. The cursor goes back to what opened it. However much is opened there, Back
 * in the browser closes it once, and is not needed again after it was closed here.
 */
function useBeside(at: Place, base: string, onNavigate: Navigate) {
  const from = useOpenedFrom();
  const back = useLatest(from.goBack);
  const beside = besideOf(at);
  const now = useRef<Beside>({});
  useEffect(() => {
    const { closes } = now.current;
    now.current.closes = undefined;
    if (beside) return;
    now.current.entered = undefined;
    if (closes === undefined) return;
    requestAnimationFrame(() => {
      back.current();
      // It was opened by a link, or by what is not there any longer.
      if (document.activeElement === document.body) document.getElementById(`message-${closes}`)?.focus();
    });
  }, [beside, back]);
  const open = (to: Parameters<typeof opened>[1]) => {
    from.remember();
    // A link can have led to what is open now, which is no step from the chat.
    if (!beside || now.current.entered === beside) now.current.entered = besideOf(to ?? {});
    onNavigate(opened(base, to), { replace: beside !== "" });
  };
  const close = () => {
    // Twice would be two steps back.
    if (now.current.closes !== undefined) return;
    now.current.closes = at.thread;
    if (now.current.entered === beside) window.history.back();
    else onNavigate(base, { replace: true });
  };
  return { close, onThread: (message: string) => open({ thread: message }), onAbout: () => (at.about ? close() : open({ about: true })) };
}

/** Saves a file that has no page of its own. */
function useSaving() {
  const download = useDownload();
  return { download, onSave: (f: { name: string; href: string }) => void download.run(f.name, saveDownload((signal) => authedFetch(f.href, { signal }), f.name)) };
}

/** What waits to be sent in a chat, or could not be. */
function useUnsentIn(chat: string) {
  const all = useSyncExternalStore(outbox.subscribe, outbox.get);
  return useMemo(() => all.filter((u) => u.chat === chat), [all, chat]);
}

interface Opened {
  place: Place;
  base: string;
  onTopic?: (message: ChatMessage) => void;
  onNavigate: Navigate;
}

/** Everything about the chat that is open: what was said, where the reader is in it, and what its messages can do. */
export function useOpenChat(chat: Chat, { place: at, base, onTopic, onNavigate }: Opened) {
  const phone = useIsMobile();
  const offline = !useOnline();
  const me = useMe();
  const talk = useTalk(chat, at.thread || at.message || undefined);
  const said = talk.data?.messages;
  const unsent = useUnsentIn(chat.id);
  const messages = useMemo(() => withUnsent(said ?? [], unsent.filter((u) => !u.reply_to), me), [said, unsent, me]);
  const replies = useMemo(() => unsent.filter((u) => u.reply_to === at.thread), [unsent, at.thread]);
  const place = useFeedPlace(messages);
  const { waiting, to: answers } = useAnswers(chat);
  const reading = useReading(chat, { talk: talk.data, answers, atEnd: place.atEnd, looks: useLooksHere() });
  const { download, onSave } = useSaving();
  const names = useReactors(said, chat);
  const refs = useProjectWork(chat);
  const beside = useBeside(at, base, onNavigate);
  const [toChange, setToChange] = useState<{ id: string }>();
  // The message took it: one that is drawn again later does not begin to change.
  useEffect(() => setToChange(undefined), [toChange]);
  const mine = lastOfMine(said);

  const on = useLatest({ onThread: beside.onThread, onUnread: reading.markNew, onTopic, onSave });
  const takesTopics = onTopic !== undefined;
  const value = useMemo<ChatPlaceValue>(() => ({
    chat, me, phone, names, refs, offline, base, toChange, waiting,
    onThread: (m) => on.current.onThread(m),
    onUnread: (m) => on.current.onUnread(m),
    onTopic: takesTopics ? (m) => on.current.onTopic?.(m) : undefined,
    onSave: (f) => on.current.onSave(f),
  }), [chat, me, phone, names, refs, offline, base, toChange, waiting, takesTopics, on]);

  const send = (m: { text: string; files: ChatMessage["files"] }) => {
    outbox.add({ chat: chat.id, ...m });
    reading.release();
    // What was written last is at the end, which may not be loaded.
    if (talk.data?.later) talk.go.mutate(undefined, { onSuccess: place.toEnd });
    else place.toEnd();
  };
  return { value, talk, messages, replies, place, readTo: reading.readTo, beside, download, send, onUp: mine && !offline ? () => setToChange({ id: mine.id }) : undefined };
}
