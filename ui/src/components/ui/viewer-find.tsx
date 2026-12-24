import * as React from "react";
import { ChevronDown, ChevronUp } from "lucide-react";

import { SearchInput } from "@/components/patterns/SearchInput";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { IconButton } from "./button";

/** The search in a file, with the place the reader is at and the way to the next one. */
export function ViewerFind({ label, value, onChange, at, count, onStep, countId, className }: {
  /** "Find a name or value" */
  label: string;
  value: string;
  onChange: (value: string) => void;
  /** Counted from 1. */
  at: number;
  count: number;
  onStep: (by: 1 | -1) => void;
  countId?: string;
  className?: string;
}) {
  const key = (e: React.KeyboardEvent) => {
    if (e.key !== "Enter") return;
    e.preventDefault();
    onStep(e.shiftKey ? -1 : 1);
  };
  const looking = value.trim() !== "";
  return (
    <div role="group" className={cn("flex min-w-0 flex-[1_1_14rem] items-center gap-1 md:max-w-90", className)}>
      <SearchInput type="search" className="min-w-0 flex-1" placeholder={label} aria-label={label} value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={key} />
      <span role="status" data-testid={countId} className={cn("shrink-0 text-xs whitespace-nowrap text-muted-foreground tabular-nums", looking && "min-w-[7ch] text-center")}>
        {looking && (count ? `${sayCount(at)} of ${sayCount(count)}` : "Not found")}
      </span>
      {looking && (
        <>
          <IconButton label="Previous match" disabled={!count} onClick={() => onStep(-1)}><ChevronUp aria-hidden /></IconButton>
          <IconButton label="Next match" disabled={!count} onClick={() => onStep(1)}><ChevronDown aria-hidden /></IconButton>
        </>
      )}
    </div>
  );
}
