import type { LucideIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { SEGMENT, SEGMENTS } from "@/components/ui/segments";
import { cn } from "@/lib/utils";

export interface SegmentedOption<T extends string> {
  value: T;
  /** The option's accessible name, and its hover copy. */
  label: string;
  /** The option's icon, shown before `text` or on its own. */
  icon?: LucideIcon;
  /** The option's visible words, e.g. "L" for "Large". Its label, where there is no icon either. */
  text?: string;
}

/**
 * A small switch between ways of showing the same thing. Each choice is a
 * button that says whether it is on: nothing under it is a tab.
 */
export function SegmentedControl<T extends string>({
  label,
  value,
  onChange,
  options,
  className,
}: {
  /** Names the group for assistive tech, e.g. "Thumbnail size". */
  label: string;
  value: T;
  onChange: (value: T) => void;
  options: SegmentedOption<T>[];
  className?: string;
}) {
  return (
    <div role="group" aria-label={label} className={cn(SEGMENTS, "shrink-0", className)}>
      {options.map((opt) => {
        const Icon = opt.icon;
        // With words, the words are the name and the label is only hover copy.
        const iconOnly = !!Icon && !opt.text;
        return (
          <Button
            key={opt.value}
            type="button"
            variant="ghost"
            aria-pressed={opt.value === value}
            aria-label={iconOnly ? opt.label : undefined}
            title={opt.label}
            onClick={() => onChange(opt.value)}
            className={cn(SEGMENT, "aria-pressed:bg-selected aria-pressed:text-link")}
          >
            {Icon && <Icon aria-hidden className="size-4 shrink-0" />}
            {opt.text ?? (!Icon && opt.label)}
          </Button>
        );
      })}
    </div>
  );
}
