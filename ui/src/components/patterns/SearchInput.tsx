import { useState } from "react";
import { Search } from "lucide-react";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

// SearchInput is the one shape a list's free-text filter takes: a ui/input with
// the magnifier inside its leading edge, so a filter bar reads as "search here"
// before any placeholder is read. The icon is decorative; the placeholder (or an
// explicit aria-label) names the field.
//
// `className` sizes the control within its bar (the wrapper is what flexes);
// input-level classes go on `inputClassName`.
//
// The box keeps the spaces at the ends of what is typed (#3696): a list holds its
// search in the address, trimmed, so the text it hands back lacks the space that
// was just typed before the next word. Such a space is no other search, and is
// not reported as one.
export function SearchInput({
  className,
  inputClassName,
  value,
  onChange,
  ...props
}: React.ComponentProps<typeof Input> & { inputClassName?: string }) {
  const [typed, setTyped] = useState("");
  const same = (text: string) => typeof value === "string" && text.trim() === value.trim();
  return (
    <div className={cn("relative", className)}>
      <Search
        aria-hidden
        className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
      />
      <Input
        type="text"
        className={cn("pl-9", inputClassName)}
        {...props}
        value={same(typed) ? typed : value}
        onChange={(e) => {
          setTyped(e.target.value);
          if (!same(e.target.value)) onChange?.(e);
        }}
      />
    </div>
  );
}
