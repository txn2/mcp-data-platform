import { ArrowDown, ArrowUp } from "lucide-react";
import { Button } from "@/components/ui/button";
import { TableHead } from "@/components/ui/table";
import { cn } from "@/lib/utils";

/**
 * A column heading that puts the table in that order when it is pressed, and
 * the other way round when it is pressed again. The arrow stands only at the
 * column the table is ordered by.
 */
export function SortableHead<K extends string>({
  label,
  sortKey,
  sortBy,
  sortDir,
  onSort,
  className,
  style,
}: {
  label: string;
  sortKey: K;
  // null when nothing is sorted yet. A caller must not stand a sentinel string
  // in for that: a table whose keys are data (a CSV's own column names) can
  // hold any string, including "".
  sortBy: K | null;
  sortDir: "asc" | "desc";
  // Left out when the table cannot be reordered now, such as while the best
  // match is first. The heading is then plain text.
  onSort?: (key: K) => void;
  className?: string;
  style?: React.CSSProperties;
}) {
  if (!onSort) return <TableHead className={className} style={style}>{label}</TableHead>;
  const active = sortBy === sortKey;
  const ascending = sortDir === "asc";
  const Arrow = ascending ? ArrowUp : ArrowDown;
  const sorted = ascending ? "ascending" : "descending";
  return (
    <TableHead aria-sort={active ? sorted : "none"} className={cn("py-0", className)} style={style}>
      <Button
        type="button"
        variant="ghost"
        onClick={() => onSort(sortKey)}
        className={cn(
          // The heading keeps the padding its page gives the column, so the words stand over the values.
          "-mx-1.5 h-11 w-[calc(100%+0.75rem)] justify-start gap-1 rounded-none border-0 px-1.5 text-xs text-muted-foreground hover:text-foreground focus-visible:-outline-offset-2 md:h-9",
          active && "font-semibold text-foreground",
          className?.includes("text-right") && "justify-end",
        )}
      >
        {label}
        {active && <Arrow aria-hidden className="size-3.5 shrink-0" />}
      </Button>
    </TableHead>
  );
}
