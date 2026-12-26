import * as React from "react";
import * as TooltipPrimitive from "@radix-ui/react-tooltip";

import { Marked } from "@/components/patterns/Marked";
import { useElementWidth } from "@/hooks/useElementWidth";
import { splitName } from "@/lib/list";
import { useTip } from "@/lib/useTip";
import { cn } from "@/lib/utils";
import { TooltipContent } from "./tooltip";

/** Opens in the portal. A new tab or window is the browser's to open. */
export const openHere = (onOpen?: () => void) => (e: React.MouseEvent) => {
  if (!onOpen || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
  e.preventDefault();
  onOpen();
};

/**
 * The name of a row, on one line. A long one is cut in its middle, and is
 * shown whole when it is pointed at or reached by keyboard.
 */
export function ListName({ name, href, onOpen, find = "", className }: {
  name: string;
  /** Left out where there is no page to open. */
  href?: string;
  onOpen?: () => void;
  /** Typed words, marked in it. The name is then cut at its end. */
  find?: string;
  className?: string;
}) {
  const start = React.useRef<HTMLElement>(null);
  const [first, last] = find ? [name, ""] : splitName(name);
  const isCut = () => start.current !== null && start.current.scrollWidth > start.current.clientWidth;
  const tip = useTip(isCut);
  const words = (
    <>
      <bdi ref={start} className="overflow-hidden text-ellipsis">{find ? <Marked text={first} find={find} /> : first}</bdi>
      {last && <bdi className="shrink-0">{last}</bdi>}
    </>
  );
  if (!href) return <span title={name} className={cn("flex min-w-0 max-w-full py-1 font-medium whitespace-pre", className)}>{words}</span>;
  return (
    <TooltipPrimitive.Provider delayDuration={300}>
      <TooltipPrimitive.Root open={tip.open} onOpenChange={tip.onOpenChange}>
        <TooltipPrimitive.Trigger asChild {...tip.trigger}>
          <a
            href={href}
            onClick={openHere(onOpen)}
            aria-label={name}
            className={cn("flex min-w-0 max-w-full rounded-sm py-1 font-medium whitespace-pre text-foreground outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring", className)}
          >
            {words}
          </a>
        </TooltipPrimitive.Trigger>
        <TooltipContent className="max-w-130 wrap-anywhere">{name}</TooltipContent>
      </TooltipPrimitive.Root>
    </TooltipPrimitive.Provider>
  );
}

/** Whether text takes more lines than it is given. */
const overflows = (el: HTMLElement) => el.scrollHeight > el.clientHeight + 1;

/** A name on up to two lines, cut in its middle when that is not enough. */
export function TwoLineName({ name, find }: { name: string; find: string }) {
  const box = React.useRef<HTMLElement>(null);
  const width = useElementWidth(box, 0);
  React.useLayoutEffect(() => {
    const el = box.current;
    // The marks on typed words are kept, so such a name is cut at its end.
    if (!el || find) return;
    el.textContent = name;
    if (!overflows(el)) return;
    const [start, end] = splitName(name);
    const letters = [...start];
    let [fits, over] = [0, letters.length];
    while (over - fits > 1) {
      const middle = (fits + over) >> 1;
      el.textContent = `${letters.slice(0, middle).join("").trimEnd()}… ${end}`;
      if (overflows(el)) over = middle;
      else fits = middle;
    }
    el.textContent = `${letters.slice(0, fits).join("").trimEnd()}… ${end}`;
  }, [name, find, width]);
  return (
    <>
      <span className="sr-only">{name}</span>
      <bdi ref={box} aria-hidden className="line-clamp-2 font-medium wrap-anywhere">{find ? <Marked text={name} find={find} /> : name}</bdi>
    </>
  );
}
