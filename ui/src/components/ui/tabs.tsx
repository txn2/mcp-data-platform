import * as React from "react";
import * as TabsPrimitive from "@radix-ui/react-tabs";

import { cn } from "@/lib/utils";
import { SEGMENT, SEGMENTS } from "./segments";

/** How many panels the tabs have on the page: a tab names its panel only when there is one. */
const PanelsContext = React.createContext<{ any: boolean; add: () => () => void }>({ any: false, add: () => () => undefined });

function Tabs({ className, orientation = "horizontal", ...props }: React.ComponentProps<typeof TabsPrimitive.Root>) {
  const [count, setCount] = React.useState(0);
  const add = React.useCallback(() => {
    setCount((n) => n + 1);
    return () => setCount((n) => n - 1);
  }, []);
  const panels = React.useMemo(() => ({ any: count > 0, add }), [count, add]);
  return (
    <PanelsContext.Provider value={panels}>
      <TabsPrimitive.Root
        data-slot="tabs"
        data-orientation={orientation}
        orientation={orientation}
        className={cn("group/tabs flex gap-3 data-[orientation=horizontal]:flex-col data-[orientation=horizontal]:*:data-[slot=tabs-list]:shrink-0", className)}
        {...props}
      />
    </PanelsContext.Provider>
  );
}

/** What the row shows of the tab before the chosen one, and the width of the fade at its end. */
const PEEK = 24;
const FADE = 44;

function showChosen(el: HTMLElement) {
  const chosen = el.querySelector<HTMLElement>("[data-state=active]");
  if (!chosen) return;
  const [from, to] = [chosen.offsetLeft, chosen.offsetLeft + chosen.offsetWidth];
  if (from < el.scrollLeft || to > el.scrollLeft + el.clientWidth - FADE) el.scrollLeft = from - PEEK;
}

/** A row that moves sideways fades where there is more to the right. */
export const FADES = "data-more:[mask-image:linear-gradient(90deg,#000_calc(100%-2.75rem),transparent)]";

/** Keeps the chosen tab in view, also when a count or another tab arrives in the row, and says whether there are more to the right. */
export function useRow(row: React.RefObject<HTMLDivElement | null>) {
  React.useEffect(() => {
    const el = row.current;
    if (!el) return;
    const look = () => el.toggleAttribute("data-more", el.scrollLeft + el.clientWidth < el.scrollWidth - 2);
    const settle = () => { showChosen(el); look(); };
    settle();
    el.addEventListener("scroll", look, { passive: true });
    const grown = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(settle);
    const watch = () => { for (const it of [el, ...el.children]) grown?.observe(it); };
    watch();
    // A tab can come later than the row, such as one that is only there when there is something in it.
    const chosen = typeof MutationObserver === "undefined" ? null : new MutationObserver(() => { watch(); settle(); });
    chosen?.observe(el, { subtree: true, childList: true, attributeFilter: ["data-state"] });
    return () => {
      el.removeEventListener("scroll", look);
      grown?.disconnect();
      chosen?.disconnect();
    };
  }, [row]);
}

type Look = "tabs" | "choice";

const LookContext = React.createContext<Look>("tabs");

const LISTS: Record<Look, string> = {
  tabs: `relative flex w-full max-w-full items-stretch gap-0.5 overflow-x-auto overflow-y-hidden border-b [scrollbar-width:none] group-data-[orientation=vertical]/tabs:w-fit group-data-[orientation=vertical]/tabs:flex-col group-data-[orientation=vertical]/tabs:border-b-0 ${FADES}`,
  choice: SEGMENTS,
};

/**
 * The row of tabs. Where they do not all fit it moves sideways, and fades
 * where there is more. A few ways to see one thing are a `choice`: one
 * control, so that they do not read as parts of the page.
 */
function TabsList({ className, look = "tabs", ...props }: React.ComponentProps<typeof TabsPrimitive.List> & { look?: Look }) {
  const row = React.useRef<HTMLDivElement>(null);
  useRow(row);
  return (
    <LookContext.Provider value={look}>
      <TabsPrimitive.List ref={row} data-slot="tabs-list" className={cn(LISTS[look], className)} {...props} />
    </LookContext.Provider>
  );
}

const TRIGGER = "inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 text-sm font-medium whitespace-nowrap text-soft-foreground outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring disabled:pointer-events-none disabled:opacity-55 data-[state=active]:text-link [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4";

const TRIGGERS: Record<Look, string> = {
  tabs: "h-11.5 border-b-2 border-transparent px-2.75 focus-visible:-outline-offset-3 data-[state=active]:border-primary md:h-9",
  choice: cn(SEGMENT, "data-[state=active]:bg-selected"),
};

/**
 * The cursor opens a tab when it moves along the row with the arrow keys. When
 * it comes from elsewhere it opens nothing: after "Stay here" it returns to the
 * tab that was pressed, which would ask the same question again.
 */
function onlyAlongTheRow(e: React.FocusEvent<HTMLElement>) {
  if (!e.currentTarget.closest('[role="tablist"]')?.contains(e.relatedTarget)) e.preventDefault();
}

function TabsTrigger({ className, onFocus, ...props }: React.ComponentProps<typeof TabsPrimitive.Trigger>) {
  const { any } = React.useContext(PanelsContext);
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      {...(!any && { "aria-controls": undefined })}
      className={cn(TRIGGER, TRIGGERS[React.useContext(LookContext)], className)}
      {...props}
      onFocus={(e) => { onFocus?.(e); onlyAlongTheRow(e); }}
    />
  );
}

function TabsContent({ className, ...props }: React.ComponentProps<typeof TabsPrimitive.Content>) {
  const { add } = React.useContext(PanelsContext);
  React.useLayoutEffect(() => add(), [add]);
  return (
    <TabsPrimitive.Content
      data-slot="tabs-content"
      className={cn("min-w-0 flex-1 outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-2 focus-visible:outline-ring", className)}
      {...props}
    />
  );
}

export { Tabs, TabsList, TabsTrigger, TabsContent };
