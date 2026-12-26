import { ApiError } from "@/api/portal/client";
import { useFilterGroups, type AttributeKind } from "@/api/portal/hooks/attributes";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { FiltersInUse } from "@/components/ui/list-filters";
import { refusalText } from "./attributeFormat";
import { parseTerm, termText } from "./attributeTerms";

const toTheFilter = () => document.querySelector<HTMLElement>("[data-attribute-filter]")?.focus();

/** The attribute filters a list carries, each taken off on its own. */
export function AttributeChips({ kind, terms, onChange }: { kind?: AttributeKind; terms: string[]; onChange: (terms: string[]) => void }) {
  const groups = useFilterGroups(kind, terms.length > 0).data;
  if (terms.length === 0 || !groups) return null;
  // An address can hold the same filter twice.
  const items = terms.map((t, i) => ({
    id: terms.indexOf(t) === i ? t : `${i}:${t}`,
    label: termText(parseTerm(t), groups),
    onRemove: () => onChange(terms.filter((_, at) => at !== i)),
  }));
  return <FiltersInUse label="Attribute filters" items={items} onClear={terms.length > 1 ? () => onChange([]) : undefined} onEmpty={toTheFilter} />;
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
