import { useEffect, useRef, useState } from "react";

import type { Chat, ChatMessage } from "@/api/portal/chatTypes";
import { useReadChat } from "@/api/portal/hooks/chats";
import { newestSeq, wroteAfter, type Talk } from "@/lib/chat/talk";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";

interface Reads {
  talk: Talk | undefined;
  /** Up to here the page knows of the replies for the reader. */
  answers: number;
  atEnd: boolean;
  /** Somebody looks at the page. */
  looks: boolean;
}

/** Where the line goes as the messages are there. `to` is left out where nothing in them is new. */
const lineAt = (messages: ChatMessage[], read: number) => ({ to: wroteAfter(messages, read) ? read : undefined });

/** The place of the newest thing that the page shows or leads to. */
const reachOf = (messages: ChatMessage[] | undefined, answers: number, told: number) => (messages ? Math.max(newestSeq(messages), answers, told) : 0);

/** The end of the chat is there to be seen. */
const showsEnd = ({ talk, atEnd, looks }: Reads) => looks && atEnd && talk?.later === false;

/**
 * For how long it is there before it was read. As a page opens, what comes after the
 * chat takes its space, and can push the end off the screen that it was on.
 */
const SEEN_AFTER_MS = 600;

/**
 * Up to where the reader has read. What is new is read once the end of the chat
 * is on a screen that somebody looks at. The line above it stays where it was
 * for as long as the chat is open.
 */
export function useReading(chat: Chat, reads: Reads) {
  const { mutate } = useReadChat(chat.id);
  const messages = reads.talk?.messages;
  const { told = 0 } = chat;
  const [line, setLine] = useState<{ to?: number }>();
  if (messages && !line) setLine(lineAt(messages, chat.read_seq));
  /** The reader marked something as new, and it stays that until they write or leave. */
  const [held, setHeld] = useState(false);
  const done = useRef(chat.read_seq);
  /** The notice that was answered by reading. One can be about what was read before: a name that was added to it. */
  const heard = useRef(0);
  /** Something new waits under the line. */
  const waits = useRef(true);
  const newest = reachOf(messages, reads.answers, told);
  const shows = showsEnd(reads);
  const reading = useDebounced(shows, SEEN_AFTER_MS) && shows && !held;

  // It can be read on another device too.
  useEffect(() => { done.current = Math.max(done.current, chat.read_seq); }, [chat.read_seq]);
  useEffect(() => {
    if (told === 0) heard.current = 0;
    const before = done.current;
    if (newest <= before && (told === 0 || told === heard.current)) return;
    if (reading) {
      waits.current = false;
      const to = Math.max(newest, before);
      done.current = to;
      heard.current = told;
      mutate(to, { onError: () => { if (done.current === to) done.current = before; } });
    } else if (!waits.current && wroteAfter(messages ?? [], before)) {
      waits.current = true;
      setLine({ to: before });
    }
  }, [newest, told, reading, messages, mutate]);

  const markNew = ({ seq }: ChatMessage) => {
    const was = { to: done.current, line };
    const back = () => {
      setHeld(false);
      setLine(was.line);
      done.current = was.to;
    };
    setHeld(true);
    setLine({ to: seq - 1 });
    done.current = seq - 1;
    mutate(seq - 1, {
      onSuccess: () => toast({ text: "Marked as new from here", undo: () => { back(); mutate(was.to); } }),
      onError: (e) => { back(); toast({ text: `It was not marked as new: ${whyNot(e)}` }); },
    });
  };
  return { readTo: line?.to, markNew, release: () => setHeld(false) };
}
