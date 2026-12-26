import { useEffect, useRef, useState } from "react";

import { authedFetch } from "@/api/authed";

/**
 * Keeps this browser's copy of a picture from outliving a new one.
 *
 * The new picture has the address of the one it replaces, and the browser
 * keeps that one for an hour. Once the new one is there it is read past the
 * cache, and the address that is shown changes with it. The old picture stays
 * in what was read until the server's answer without it arrives, so nothing is
 * read again before that answer was seen.
 */
export function useFreshTile(src: string | undefined, drawing: boolean) {
  const [asked, setAsked] = useState(false);
  const [times, setTimes] = useState(0);
  const cleared = useRef(false);
  useEffect(() => {
    if (drawing) cleared.current = true;
  }, [drawing]);
  useEffect(() => {
    if (!asked || drawing || !cleared.current || !src) return;
    setAsked(false);
    cleared.current = false;
    void authedFetch(src, { cache: "reload" }).catch(() => {}).finally(() => setTimes((n) => n + 1));
  }, [asked, drawing, src]);
  return { ask: () => setAsked(true), shown: src && times > 0 ? `${src}&r=${times}` : src };
}
