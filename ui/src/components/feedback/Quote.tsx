import { cn } from "@/lib/utils";

/** The passage a thread is about, as it was when it was written. */
export function Quote({ text, whole = false, gone = false }: { text: string; /** In the thread itself. In a list it is one line. */ whole?: boolean; /** The page no longer has it. */ gone?: boolean }) {
  return (
    <span className={cn("block min-w-0 border-l-3 pl-2 text-soft-foreground", gone ? "border-l-border" : "border-l-primary", whole ? "wrap-anywhere whitespace-pre-line" : "truncate text-xs")}>
      {text}
      {gone && <span className="block text-xs text-muted-foreground">This passage is no longer in the asset.</span>}
    </span>
  );
}
