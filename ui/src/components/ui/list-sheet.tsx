import * as React from "react";
import { ArrowDown, ArrowUp, ChevronLeft, ChevronRight, SearchX, type LucideIcon } from "lucide-react";

import { DrawerShell } from "@/components/patterns/DrawerShell";
import { sayCount } from "@/lib/values";
import { Button, IconButton } from "./button";
import { Loading, NotLoaded, Say } from "./say";

/** The way through the list a row came from. */
export interface Neighbors {
  /** Counted from 0. */
  at: number;
  total: number;
  onStep: (by: 1 | -1) => void;
}

const TYPING = "input:not([type=radio]), textarea, select, [contenteditable=true]";
const WINDOWS = "[role=dialog], [role=alertdialog], [role=menu]";

/** Whether a key was meant for something else: a field, or a question or menu that is open over the sheet. */
function isElsewhere(target: EventTarget | null, footer: HTMLElement | null) {
  if (!(target instanceof HTMLElement)) return false;
  const window = target.closest(WINDOWS);
  return target.matches(TYPING) || (window !== null && !window.contains(footer));
}

/** Letters that do something on this page, unless a person is typing or a window is open over it. `home` is a part of the page they belong to. */
export function useLetterKeys(keys: Partial<Record<string, () => void>>, home: React.RefObject<HTMLElement | null>) {
  const latest = React.useRef(keys);
  // The keys work from the moment that what they belong to is seen.
  React.useLayoutEffect(() => {
    latest.current = keys;
  });
  React.useLayoutEffect(() => {
    const press = (e: KeyboardEvent) => {
      const act = latest.current[e.key];
      if (!act || e.repeat || e.metaKey || e.ctrlKey || e.altKey || isElsewhere(e.target, home.current)) return;
      // The letter is not also typed into a window that it opens.
      e.preventDefault();
      act();
    };
    document.addEventListener("keydown", press);
    return () => document.removeEventListener("keydown", press);
  }, [home]);
}

/** J and K go through the list, as they do in mail. */
function useKeys({ at, total, onStep }: Neighbors, footer: React.RefObject<HTMLElement | null>) {
  const step = (by: 1 | -1) => () => {
    if (at + by >= 0 && at + by < total) onStep(by);
  };
  useLetterKeys({ j: step(1), k: step(-1) }, footer);
}

/** Previous and Next, for the foot of a sheet that shows one row. J and K do the same. */
export function ListSteps({ steps, name, onClose }: { steps: Neighbors; /** What is shown now, read out after a step. */ name?: string; onClose: () => void }) {
  const box = React.useRef<HTMLDivElement>(null);
  const { at, total, onStep } = steps;
  useKeys(steps, box);
  return (
    <div ref={box} className="flex items-center gap-2">
      <Button type="button" variant="outline" reason={at === 0 && "This is the first item."} onClick={() => onStep(-1)}><ArrowUp />Previous</Button>
      <Button type="button" variant="outline" reason={at === total - 1 && "This is the last item."} onClick={() => onStep(1)}><ArrowDown />Next</Button>
      <span role="status" className="text-xs text-muted-foreground">{sayCount(at + 1)} of {sayCount(total)}{name && <span className="sr-only">: {name}</span>}</span>
      <span className="ml-auto text-xs text-muted-foreground max-md:hidden">Press J or K to move</span>
      <Button type="button" variant="outline" className="ml-auto md:hidden" onClick={onClose}>Close</Button>
    </div>
  );
}

/** The same way through a list, for the head of a page that shows one row whole. */
export function StepButtons({ steps }: { steps: Neighbors }) {
  const box = React.useRef<HTMLDivElement>(null);
  const { at, total, onStep } = steps;
  useKeys(steps, box);
  if (total < 2) return null;
  return (
    <div ref={box} className="flex items-center gap-1">
      <span role="status" className="px-1 text-muted-foreground">{sayCount(at + 1)} of {sayCount(total)}</span>
      <IconButton label="Previous (K)" reason={at === 0 && "This is the first item."} onClick={() => onStep(-1)}><ChevronLeft aria-hidden /></IconButton>
      <IconButton label="Next (J)" reason={at === total - 1 && "This is the last item."} onClick={() => onStep(1)}><ChevronRight aria-hidden /></IconButton>
    </div>
  );
}

/**
 * One row of a list, whole, beside it. `useListItem` gives everything but the
 * title and what is shown. It stays open while the reader goes through the list.
 */
export function ListSheet({ id, icon, title, name, what, load, onAgain, steps, onClose, children }: {
  id: string;
  icon: LucideIcon;
  title: string;
  /** The name of the row, when the title does not say it. */
  name?: string;
  /** "This change", for when it could not be shown. */
  what: string;
  load?: "loading" | "failed" | "gone";
  onAgain: () => void;
  steps?: Neighbors;
  onClose: () => void;
  children: React.ReactNode;
}) {
  const top = React.useRef<HTMLDivElement>(null);
  React.useEffect(() => {
    // Another row starts at its top.
    const body = top.current?.parentElement;
    if (body) body.scrollTop = 0;
  }, [id]);
  return (
    <DrawerShell title={title} icon={icon} readOnly onClose={onClose} footer={steps && <ListSteps steps={steps} name={load ? undefined : (name ?? title)} onClose={onClose} />}>
      <div ref={top} key={id} className="grid grid-cols-[minmax(0,1fr)] gap-5">
        {load === "loading" && <Loading />}
        {load === "failed" && <NotLoaded small what={what} onRetry={onAgain} />}
        {load === "gone" && <Say small icon={SearchX} title={`${what} was not found`} actions={<Button type="button" variant="outline" onClick={onClose}>Go to list</Button>}>It may have been deleted, or the link is incomplete.</Say>}
        {!load && children}
      </div>
    </DrawerShell>
  );
}
