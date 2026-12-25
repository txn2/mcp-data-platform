import type { ReactNode } from "react";

import { FilterButton, FiltersInUse, sayInUse, type ListFilter } from "@/components/ui/list-filters";
import type { ListState } from "@/lib/list";

/** The filters of a list that is no table, and those in use, each with its way out. */
export function FilterBar({ filters, state, onState, children }: { filters: ListFilter[]; state: ListState; onState: (state: ListState) => void; /** A search beside them. */ children?: ReactNode }) {
  const set = (id: string, values: string[]) => onState({ ...state, page: 1, filters: { ...state.filters, [id]: values } });
  const used = filters.filter((f) => state.filters[f.id]?.length);
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        {children}
        {filters.map((f) => <FilterButton key={f.id} filter={f} chosen={state.filters[f.id] ?? []} onChange={(values) => set(f.id, values)} />)}
      </div>
      {used.length > 0 && <FiltersInUse items={used.map((f) => ({ id: f.id, label: sayInUse(f, state.filters[f.id]!), onRemove: () => set(f.id, []) }))} onClear={used.length > 1 ? () => onState({ ...state, page: 1, filters: {} }) : undefined} />}
    </>
  );
}
