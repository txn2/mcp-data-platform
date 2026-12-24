import { Star } from "lucide-react";
import { Button } from "@/components/ui/button";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";

const ALL = [1, 2, 3, 4, 5];
const on = "fill-warn text-warn";

/** A rating that was given. */
export function Stars({ value }: { value: number }) {
  return (
    <span role="img" aria-label={`${value} of 5 stars`} className="inline-flex gap-0.5 align-[-0.125em]">
      {ALL.map((n) => <Star key={n} aria-hidden className={cn("size-3.5", n <= value ? on : "text-muted-foreground")} />)}
    </span>
  );
}

/** Choosing a rating: five buttons. */
export function StarsField({ value, onChange }: { /** 0 until one is chosen. */ value: number; onChange: (value: number) => void }) {
  return (
    <div role="group" aria-label="Stars" className="flex">
      {ALL.map((n) => (
        <Button key={n} type="button" variant="ghost" size="icon" aria-label={plural(n, "star")} aria-pressed={n <= value} onClick={() => onChange(n)}>
          <Star aria-hidden className={cn("size-5.5", n <= value ? on : "text-muted-foreground")} />
        </Button>
      ))}
    </div>
  );
}
