import { Button } from "@/components/ui/button";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";

export interface Chip {
  value: string;
  label: string;
  count?: number;
}

/** A few ways to narrow a list, one press each. On a phone the row moves sideways. */
export function Chips({ label, chips, value, onChange, className }: { label: string; chips: Chip[]; value: string; onChange: (value: string) => void; className?: string }) {
  return (
    <div role="group" aria-label={label} className={cn("flex items-center gap-1.5 max-md:-mx-3 max-md:overflow-x-auto max-md:px-3 max-md:py-0.5 max-md:[scrollbar-width:none] md:flex-wrap", className)}>
      {chips.map((c) => (
        <Button
          key={c.value}
          type="button"
          variant="outline"
          aria-pressed={c.value === value}
          onClick={() => onChange(c.value)}
          className={cn("shrink-0 rounded-full px-3 font-normal", c.value === value && "border-primary bg-selected")}
        >
          {c.label}
          {c.count !== undefined && <span className="text-xs text-muted-foreground tabular-nums">{sayCount(c.count)}</span>}
        </Button>
      ))}
    </div>
  );
}
