import { useRef, useState } from "react";

const always = () => true;

/** Whether the page is scrolling at this moment: the event now being handled says so. */
const scrolls = () => window.event?.type === "scroll";

/**
 * Whether the text of a control is shown. Radix closes it on any scroll, and a
 * control reached by keyboard is scrolled into view, which closed its text as it
 * opened. While the control has the keyboard, scrolling leaves its text open.
 */
export function useTip(mayOpen: () => boolean = always) {
  const [open, setOpen] = useState(false);
  const held = useRef(false);
  return {
    open,
    show: () => setOpen(true),
    onOpenChange(on: boolean) {
      if (!on && held.current && scrolls()) return;
      setOpen(on && mayOpen());
    },
    /** For the control itself. */
    trigger: {
      onFocus: () => { held.current = true; },
      onBlur: () => { held.current = false; },
    },
  };
}
