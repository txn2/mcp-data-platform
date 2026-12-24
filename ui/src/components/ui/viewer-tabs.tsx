import * as React from "react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";

export interface ViewerTab {
  id: string;
  /** "Summary", or "Notes (hidden)" */
  label: string;
}

const KEYS: Record<string, (at: number, count: number) => number> = {
  ArrowLeft: (at, count) => (at - 1 + count) % count,
  ArrowRight: (at, count) => (at + 1) % count,
  Home: () => 0,
  End: (_, count) => count - 1,
};

/** The sheets of a workbook, under the table as in a spreadsheet. On a phone they are a list. */
export function ViewerTabs({ label, tabs, value, onChange, focus = false }: {
  /** "Sheet" */
  label: string;
  tabs: ViewerTab[];
  value: string;
  onChange: (id: string) => void;
  /** Takes the cursor when it appears, where choosing drew it anew. */
  focus?: boolean;
}) {
  const phone = useIsMobile();
  const chosen = React.useRef<HTMLButtonElement>(null);
  // With the drawing itself: a key pressed before the cursor is back would be lost.
  React.useLayoutEffect(() => {
    if (!focus) return;
    chosen.current?.focus();
    chosen.current?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }, [focus]);
  if (phone) {
    return (
      <div className="flex shrink-0 items-center gap-2 border-t px-3 py-2">
        <Select value={value} onValueChange={onChange}>
          <SelectTrigger ref={chosen} aria-label={label} className="min-w-0 flex-1"><SelectValue /></SelectTrigger>
          <SelectContent>{tabs.map((t) => <SelectItem key={t.id} value={t.id}>{t.label}</SelectItem>)}</SelectContent>
        </Select>
      </div>
    );
  }
  const press = (e: React.KeyboardEvent, at: number) => {
    const to = KEYS[e.key]?.(at, tabs.length);
    if (to === undefined) return;
    e.preventDefault();
    onChange(tabs[to]!.id);
    (e.currentTarget.parentElement?.children[to] as HTMLElement | undefined)?.focus();
  };
  return (
    <div role="tablist" aria-label={`${label}s`} className="flex shrink-0 overflow-x-auto border-t bg-background">
      {tabs.map((t, i) => {
        const on = t.id === value;
        return (
          <button
            key={t.id}
            ref={on ? chosen : undefined}
            type="button"
            role="tab"
            aria-selected={on}
            tabIndex={on ? 0 : -1}
            onClick={() => onChange(t.id)}
            onKeyDown={(e) => press(e, i)}
            className={cn("h-control max-w-60 shrink-0 cursor-pointer truncate border-t-2 border-r border-t-transparent px-3.5 text-soft-foreground outline-none hover:bg-accent focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring", on && "border-t-primary bg-card font-medium text-foreground")}
          >
            {t.label}
          </button>
        );
      })}
    </div>
  );
}
