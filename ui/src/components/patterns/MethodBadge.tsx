import { cn } from "@/lib/utils";

// An HTTP method reads as a color before it reads as a word, which is what
// makes a long operation index scannable. Shared by the operation browser and
// the persona editor's API-endpoint scope, so one method reads the same in the
// page that lists what an API exposes and in the page that decides who reaches
// it. The palette is the semantic one the
// portal already uses rather than a set of raw hues, so it holds in both themes:
// reads are neutral, writes take the selected tint, and a delete is destructive.
const METHOD_CLASS: Record<string, string> = {
  GET: "bg-muted text-soft-foreground",
  HEAD: "bg-muted text-soft-foreground",
  OPTIONS: "bg-muted text-soft-foreground",
  POST: "bg-selected text-link",
  PUT: "bg-selected text-link",
  PATCH: "bg-selected text-link",
  DELETE: "bg-muted text-destructive",
  // A graphql connection has no HTTP method to name an operation by: its
  // kind is what a persona rule names and what the catalog reports, and it
  // splits the same way, so it takes the same two colors (#1745).
  QUERY: "bg-muted text-soft-foreground",
  MUTATION: "bg-selected text-link",
};

/** MethodBadge renders one method as a fixed-width chip: an HTTP verb,
 * or a GraphQL operation kind where that is what names an operation. */
export function MethodBadge({ method, className }: { method: string; className?: string }) {
  const upper = method.toUpperCase();
  return (
    <span
      className={cn(
        "inline-block shrink-0 rounded px-1.5 py-0.5 text-center font-mono text-xs font-semibold uppercase leading-4",
        METHOD_CLASS[upper] ?? "bg-muted text-muted-foreground",
        className,
      )}
    >
      {upper}
    </span>
  );
}
