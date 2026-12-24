import { useRef, useState, type ReactNode } from "react";
import { SlidersHorizontal } from "lucide-react";
import { Button } from "@/components/ui/button";
import { FiltersInUse } from "@/components/ui/list-filters";
import { BottomSheet } from "./BottomSheet";

/** One filter in use, with a button that takes it off. */
export interface ActiveFilter {
  key: string;
  label: string;
  onClear: () => void;
}

/**
 * PhoneFilterBar is a list's filter bar on a phone (#2723): the scope and the
 * search stay on screen, every other filter folds behind a Filters button that
 * counts the ones in use, and each one in use can be taken off below it. The ordering and the layout toggle stay beside the button.
 */
export function PhoneFilterBar({
  scope,
  search,
  filters,
  active,
  sort,
  view,
  action,
  showLabel = "Done",
}: {
  scope?: ReactNode;
  search: ReactNode;
  /** The controls the sheet holds, each laid out full width. */
  filters: ReactNode;
  active: ActiveFilter[];
  sort?: ReactNode;
  view?: ReactNode;
  /** A page action that stays on screen (New Collection). */
  action?: ReactNode;
  /** The sheet's closing button, "Show 6 assets" when the count is known. */
  showLabel?: string;
}) {
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  return (
    <div className="flex flex-col gap-2.5" data-testid="phone-filter-bar">
      {scope && (
        <div className="[&_[role=tab]]:min-w-0 [&_[role=tablist]]:grid [&_[role=tablist]]:w-full [&_[role=tablist]]:auto-cols-fr [&_[role=tablist]]:grid-flow-col">
          {scope}
        </div>
      )}
      <div className="[&>*]:w-full">{search}</div>
      <div className="flex flex-wrap items-center gap-2">
        <Button ref={button} type="button" variant="outline" className="h-11 min-w-fit flex-1" onClick={() => setOpen(true)}>
          <SlidersHorizontal />
          Filters
          {active.length > 0 && (
            <span className="inline-flex size-5 items-center justify-center rounded-full bg-primary text-xs text-primary-foreground">
              {active.length}
            </span>
          )}
        </Button>
        {sort}
        {view}
      </div>
      {active.length > 0 && (
        <FiltersInUse
          items={active.map((f) => ({ id: f.key, label: f.label, onRemove: f.onClear }))}
          onEmpty={() => button.current?.focus()}
        />
      )}
      {action}
      <BottomSheet
        open={open}
        onOpenChange={setOpen}
        title="Filters"
        footer={
          <>
            <Button
              type="button"
              variant="outline"
              className="h-12 flex-1"
              disabled={active.length === 0}
              onClick={() => active.forEach((f) => f.onClear())}
            >
              Clear all
            </Button>
            <Button type="button" className="h-12 flex-[2]" onClick={() => setOpen(false)}>
              {showLabel}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4 [&_button[role=combobox]]:w-full [&>*]:w-full">{filters}</div>
      </BottomSheet>
    </div>
  );
}
