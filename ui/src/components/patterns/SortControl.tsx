import { FilterSelect, type FilterOption } from "@/components/patterns/FilterSelect";
import { defaultDirFor, orderOf, type ListSort } from "@/components/listSort";
import { Button } from "@/components/ui/button";
import { sayDirection, type ListOrder } from "@/lib/list";
import { cn } from "@/lib/utils";

/**
 * How a list is ordered: by which column, and which way, in words. A column
 * starts the way its heading would start it, so the two never disagree.
 */
export function SortControl<K extends string>({
  value,
  onChange,
  options,
  orders,
  disabled = false,
  className,
}: {
  value: ListSort<K>;
  onChange: (sort: ListSort<K>) => void;
  options: FilterOption[];
  /** What each column holds, where its name does not say so. */
  orders?: Partial<Record<K, ListOrder>>;
  /** While something else orders the list, such as a search with the best match first. */
  disabled?: boolean;
  className?: string;
}) {
  const order = (key: K) => orders?.[key] ?? orderOf(key);
  const choose = (key: string) => {
    if (key !== value.key) onChange({ key: key as K, dir: defaultDirFor(key, orders?.[key as K]) });
  };
  return (
    <div className={cn("flex min-w-0 items-center gap-2", className)}>
      <FilterSelect label="Sort by" value={value.key} onChange={choose} options={options} disabled={disabled} className="min-w-30 flex-1" />
      <Button type="button" variant="outline" disabled={disabled} onClick={() => onChange({ ...value, dir: value.dir === "asc" ? "desc" : "asc" })}>
        {sayDirection(order(value.key), value.dir)}
      </Button>
    </div>
  );
}
