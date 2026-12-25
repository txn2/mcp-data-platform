import { useCallback, useEffect, useState } from "react";
import { isCollapsingRoute } from "@/lib/portalRoutes";
import type { PanelName } from "./nav/Rail";
import { panelOf } from "./nav/panels";
import { useRemembered } from "./nav/remembered";

/** From this width a panel stands beside the bar rather than over the page. */
const ROOM_FOR_A_COLUMN = 1024;

function useRoom(): boolean {
  const [room, setRoom] = useState(() => window.innerWidth >= ROOM_FOR_A_COLUMN);
  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia(`(min-width: ${ROOM_FOR_A_COLUMN}px)`);
    const changed = (e: MediaQueryListEvent) => setRoom(e.matches);
    mq.addEventListener("change", changed);
    return () => mq.removeEventListener("change", changed);
  }, []);
  return room;
}

/**
 * usePanel is what stands beside the bar. A section with something to list
 * keeps its panel as a column until it is hidden, and it stays hidden then. A
 * page that wants the width (one asset, one prompt, Settings) goes without it,
 * which changes nothing for the other pages.
 */
export function usePanel(route: string, section: string | undefined) {
  const room = useRoom();
  const [kept, setKept] = useRemembered("portal-panel", true);
  const [over, setOver] = useState<PanelName | null>(null);
  const [from, setFrom] = useState<PanelName | null>(null);
  const exists = panelOf(section) !== undefined;
  const wantsWidth = isCollapsingRoute(route);
  const docked = exists && room && !wantsWidth && kept;

  const close = useCallback(() => {
    setOver(null);
    setFrom(null);
  }, []);
  const toggle = useCallback((panel: PanelName) => setOver((was) => (was === panel ? null : panel)), []);
  /** On a phone one panel leads to another, and back. */
  const step = useCallback((panel: PanelName, back: PanelName | null) => {
    setOver(panel);
    setFrom(back);
  }, []);
  const show = () => {
    if (room) setKept(true);
    else setOver("here");
  };
  const hide = () => setKept(false);
  return { docked, over, from, hidden: exists && !docked && !wantsWidth, without: exists && wantsWidth, close, toggle, step, show, hide };
}
