import * as React from "react";
import * as TooltipPrimitive from "@radix-ui/react-tooltip";

import { useTip } from "@/lib/useTip";
import { TooltipContent } from "./tooltip";

/** Radix closes on a press. A control that is off says why instead. */
const pressed = (show: () => void) => ({
  onPointerDown: (e: React.PointerEvent) => e.preventDefault(),
  onClick: (e: React.MouseEvent) => { e.preventDefault(); show(); },
});

/**
 * A short explanation of one control, shown when it is pointed at or reached by
 * keyboard. A finger cannot point, so with `touch` a press shows it as well:
 * that is for a control that is off, whose press does nothing else.
 *
 * `describes` is off when the text is the control's own name, which a screen
 * reader already says. With no text there is nothing to show, and the control
 * is left in its place, so it keeps the keyboard when its text comes and goes.
 */
export function Hint({
  text,
  children,
  describes: described = true,
  touch: touched = true,
}: {
  text: React.ReactNode;
  children: React.ReactElement;
  describes?: boolean;
  touch?: boolean;
}) {
  const tip = useTip();
  const id = React.useId();
  const says = Boolean(text);
  const describes = says && described;
  const touch = says && touched;
  return (
    <TooltipPrimitive.Provider delayDuration={300}>
      <TooltipPrimitive.Root open={says && tip.open} onOpenChange={tip.onOpenChange}>
        <TooltipPrimitive.Trigger
          asChild
          {...tip.trigger}
          // While it is open Radix names the shown text itself.
          {...(describes && !tip.open ? { "aria-describedby": id } : {})}
          {...(touch && pressed(tip.show))}
        >
          {children}
        </TooltipPrimitive.Trigger>
        <TooltipContent className="max-w-72 text-pretty">{text}</TooltipContent>
      </TooltipPrimitive.Root>
      {describes && <span id={id} hidden>{text}</span>}
    </TooltipPrimitive.Provider>
  );
}
