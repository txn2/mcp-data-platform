import * as React from "react";
import * as TooltipPrimitive from "@radix-ui/react-tooltip";

import { TooltipContent } from "./tooltip";

/**
 * A short explanation of one control, shown when it is pointed at or reached by
 * keyboard. A finger cannot point, so with `touch` a press shows it as well:
 * that is for a control that is off, whose press does nothing else.
 *
 * `describes` is off when the text is the control's own name, which a screen
 * reader already says.
 */
export function Hint({
  text,
  children,
  describes = true,
  touch = true,
}: {
  text: React.ReactNode;
  children: React.ReactElement;
  describes?: boolean;
  touch?: boolean;
}) {
  const [open, setOpen] = React.useState(false);
  const id = React.useId();
  return (
    <TooltipPrimitive.Provider delayDuration={300}>
      <TooltipPrimitive.Root open={open} onOpenChange={setOpen}>
        <TooltipPrimitive.Trigger
          asChild
          // While it is open Radix names the shown text itself.
          {...(describes && !open ? { "aria-describedby": id } : {})}
          // Radix closes on a press. A control that is off says why instead.
          onPointerDown={touch ? (e) => e.preventDefault() : undefined}
          onClick={touch ? (e) => { e.preventDefault(); setOpen(true); } : undefined}
        >
          {children}
        </TooltipPrimitive.Trigger>
        <TooltipContent className="max-w-72 text-pretty">{text}</TooltipContent>
      </TooltipPrimitive.Root>
      {describes && <span id={id} hidden>{text}</span>}
    </TooltipPrimitive.Provider>
  );
}
