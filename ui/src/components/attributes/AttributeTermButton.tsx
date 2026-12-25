import type { ComponentProps } from "react";

import { AttributeFilter } from "./AttributeFilter";
import { termsOf, withTerms } from "./termList";

type Filters = Record<string, string[]>;

/** The attribute filter of a list that keeps its conditions among its other filters. */
export function AttributeTermButton({ filters, onFilters, ...rest }: Omit<ComponentProps<typeof AttributeFilter>, "terms" | "onChange"> & { filters: Filters; onFilters: (filters: Filters) => void }) {
  return <AttributeFilter {...rest} terms={termsOf(filters)} onChange={(terms) => onFilters(withTerms(filters, terms))} />;
}
