import { X } from "lucide-react";
import { ApiError } from "@/api/portal/client";
import { useFilterGroups, type AttributeKind, type AttributeReason } from "@/api/portal/hooks/attributes";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { refusalText } from "./attributeFormat";
import { parseTerm, termText } from "./attributeTerms";

/** AttributeChips is the attribute filters a list carries, each taken off on its own, and Clear. */
export function AttributeChips({
  kind,
  terms,
  matches,
  onChange,
}: {
  kind?: AttributeKind;
  terms: string[];
  /** Why the listed items match: what a filter named by id reads as. */
  matches?: Record<string, AttributeReason[]>;
  onChange: (terms: string[]) => void;
}) {
  const groups = useFilterGroups(kind, terms.length > 0).data;
  if (terms.length === 0 || !groups) return null;
  return (
    <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Attribute filters">
      {terms.map((t, i) => {
        const text = termText(parseTerm(t), groups, matches);
        return (
          <span key={`${i}:${t}`} className="inline-flex items-center gap-1 rounded-full bg-primary/10 px-2.5 py-1 text-xs text-primary">
            {text}
            <button type="button" aria-label={`Remove ${text}`} className="rounded-full hover:bg-primary/15" onClick={() => onChange(terms.filter((_, j) => j !== i))}>
              <X className="size-3.5" />
            </button>
          </span>
        );
      })}
      <Button type="button" variant="ghost" size="sm" onClick={() => onChange([])}>
        Clear
      </Button>
    </div>
  );
}

/** FilterRefused says a filter in the address cannot be used, and what to do about it. */
export function FilterRefused({ error, nouns }: { error: Error; nouns: string }) {
  if (!(error instanceof ApiError) || error.status !== 400) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{refusalText(error, "The list could not be read.")}</AlertDescription>
      </Alert>
    );
  }
  return (
    <Alert variant="destructive">
      <AlertTitle>This filter can&apos;t be used</AlertTitle>
      <AlertDescription>
        <p>{refusalText(error, "")}</p>
        <p>Remove it to see your {nouns}.</p>
      </AlertDescription>
    </Alert>
  );
}

/** NothingMatches is a list whose filters leave nothing in it. */
export function NothingMatches({ noun, onClear }: { noun: string; onClear: () => void }) {
  return (
    <div className="space-y-3 rounded-xl border bg-card p-5">
      <p className="text-sm text-muted-foreground">No {noun} matches these filters.</p>
      <Button type="button" variant="outline" size="sm" onClick={onClear}>
        Clear filters
      </Button>
    </div>
  );
}
