import type { FilterChoice } from "@/components/ui/list-filters";

/** The one choice of a filter that is on or off. It has a number also when nothing matches it. */
export const only = (choices: FilterChoice[], value: string): FilterChoice[] => [{ value, count: choices.find((c) => c.value === value)?.count ?? 0 }];
