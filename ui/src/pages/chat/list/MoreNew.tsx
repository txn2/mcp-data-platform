import { useCallback, useEffect, useState, type RefObject } from "react";
import { ArrowDown, ArrowUp } from "lucide-react";

import type { Chat } from "@/api/portal/chatTypes";
import { Button } from "@/components/ui/button";

const newIn = (box: HTMLElement) => [...box.querySelectorAll<HTMLElement>("[data-new]")];

/** The nearest row with something new that is out of sight, and where it is. */
function outOfSight(box: HTMLElement): { row: HTMLElement; below: boolean } | undefined {
  const { top, bottom } = box.getBoundingClientRect();
  const rows = newIn(box).map((row) => ({ row, at: row.getBoundingClientRect() }));
  const below = rows.find(({ at }) => at.top + at.height / 2 > bottom);
  if (below) return { row: below.row, below: true };
  const above = rows.reverse().find(({ at }) => at.top + at.height / 2 < top);
  return above && { row: above.row, below: false };
}

/** The way to new messages in a channel that the list does not show now: its order never changes for them. */
export function MoreNew({ box, chats }: { box: RefObject<HTMLElement | null>; chats: Chat[] }) {
  const [where, setWhere] = useState<"above" | "below">();
  const look = useCallback(() => {
    const found = box.current && outOfSight(box.current);
    setWhere(found ? (found.below ? "below" : "above") : undefined);
  }, [box]);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    look();
    el.addEventListener("scroll", look, { passive: true });
    const size = new ResizeObserver(look);
    size.observe(el);
    return () => {
      el.removeEventListener("scroll", look);
      size.disconnect();
    };
  }, [box, look, chats]);
  if (!where) return null;
  const Icon = where === "below" ? ArrowDown : ArrowUp;
  const go = () => {
    const found = box.current && outOfSight(box.current);
    found?.row.scrollIntoView({ block: "center" });
    found?.row.focus({ preventScroll: true });
  };
  return <Button type="button" size="sm" className="absolute bottom-3 left-1/2 z-3 -translate-x-1/2 rounded-full shadow-lg" onClick={go}><Icon aria-hidden />More new messages</Button>;
}
