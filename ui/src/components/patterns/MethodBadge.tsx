import { cn } from "@/lib/utils";

// What an operation does to the data reads as a color before it reads as a
// word: reading, changing and deleting. Shared by every page that lists the
// operations of a service, so that one method looks the same in each.
const READS = new Set(["GET", "HEAD", "OPTIONS", "QUERY"]);

// GraphQL has no methods. What it calls a mutation changes data.
const WORDS: Record<string, string> = { QUERY: "Query", MUTATION: "Change" };

function toneOf(method: string) {
  if (READS.has(method)) return "text-link";
  return method === "DELETE" ? "text-destructive" : "text-warn";
}

/** One method, all of the same width, so that the names beside them line up. */
export function MethodBadge({ method, className }: { method: string; className?: string }) {
  const upper = method.toUpperCase();
  return (
    <span className={cn("inline-block h-fit min-w-15 shrink-0 rounded-sm border bg-card px-1.5 py-0.5 text-center text-xs leading-4 font-semibold", toneOf(upper), className)}>
      {WORDS[upper] ?? upper}
    </span>
  );
}
