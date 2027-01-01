import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { chatsChange, writersChanged } from "@/api/portal/hooks/chats";
import { unreadCountKey } from "@/api/portal/hooks/notifications";
import { refreshWaiting } from "@/api/portal/hooks/waiting";
import { desktopApp } from "@/lib/desktopApp";
import { sayLive } from "@/lib/liveUpdates";
import { useAuthStore } from "@/stores/auth";
import { alertTo, noteAlerted, testAlert } from "./alerts";
import { everyItemChanged, followItems, itemChanged } from "./items";
import { share, type Shared } from "./share";
import type { LiveEvent } from "./stream";

/** Reads what is new when the server says that something is (#3601). Without that every one of these is read at an interval. */
export function useLiveUpdates() {
  const qc = useQueryClient();
  const who = useAuthStore((s) => s.user?.user_id);
  const how = useAuthStore((s) => s.authMethod);
  const expired = useAuthStore((s) => s.sessionExpired);
  useEffect(() => {
    if (!who || expired) return;
    const inbox = () => {
      void qc.invalidateQueries({ queryKey: unreadCountKey });
      refreshWaiting(qc);
    };
    const chats = chatsChange(qc);
    const everything = () => {
      inbox();
      chats.read();
      everyItemChanged();
    };
    const on: Record<string, (id: string, leads: boolean) => void> = {
      inbox,
      again: everything,
      discussion: itemChanged,
      chat: (id) => {
        itemChanged(`chat:${id}`);
        chats.read();
      },
      chat_writing: (id) => writersChanged(qc, id),
      alert: (id, leads) => (leads ? void alertTo(id, tabs) : noteAlerted(id)),
      test: (id, leads) => leads && testAlert(id),
    };
    const tabs: Shared = share({
      name: `portal-live:${how}:${who}`,
      app: desktopApp() !== undefined,
      onEvent: ({ kind, id = "" }: LiveEvent, leads) => on[kind]?.(id, leads),
      onGap: everything,
      onLive: sayLive,
    });
    const unfollow = followItems((items) => tabs.watch(items));
    return () => {
      unfollow();
      chats.stop();
      tabs.stop();
    };
  }, [qc, who, how, expired]);
}

const BASE = "/portal";

/** What the desktop app shows of the page: the number on its icon, and the page a clicked alert is about (#3752). */
export function useDesktopFrame(inbox: { count: number } | undefined, go: (path: string) => void) {
  const waiting = inbox?.count ?? 0;
  useEffect(() => desktopApp()?.setUnread(waiting), [waiting]);
  const run = useRef(go);
  run.current = go;
  useEffect(() => desktopApp()?.onOpen((path) => {
    if (path.startsWith(`${BASE}/`)) run.current(path.slice(BASE.length));
  }), []);
}
