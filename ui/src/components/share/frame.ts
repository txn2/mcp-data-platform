import { createContext, useContext, useEffect } from "react";

import type { SheetQuestion } from "@/components/ui/sheet";
import { useLatest } from "@/lib/useLatest";

/** What a part of the dialog needs of the dialog itself. */
export interface ShareFrame {
  /** What Enter and the main button do now. The parts share one form. */
  send: { current: (() => void) | null };
  /** Tells the dialog what would be lost by leaving, or null. */
  setLost: (question: SheetQuestion | null) => void;
  /** Goes on at once, or once the reader has agreed to lose what is typed. */
  leave: (then: () => void) => void;
}

export const ShareFrameContext = createContext<ShareFrame | null>(null);

export function useShareFrame(): ShareFrame {
  return useContext(ShareFrameContext)!;
}

/** Makes this what the dialog's form does, while the part is there and `on`. */
export function useSend(send: () => void, on = true) {
  const frame = useShareFrame();
  const latest = useLatest(send);
  useEffect(() => {
    if (!on) return;
    const run = () => latest.current();
    frame.send.current = run;
    return () => {
      if (frame.send.current === run) frame.send.current = null;
    };
  }, [frame, latest, on]);
}

/** Has the dialog ask before what is typed here is lost. */
export function useGuard(title: string, text: string, on: boolean, leave = "Discard") {
  const { setLost } = useShareFrame();
  useEffect(() => {
    setLost(on ? { title, text, leave, stay: "Keep editing" } : null);
    return () => setLost(null);
  }, [setLost, title, text, leave, on]);
}
