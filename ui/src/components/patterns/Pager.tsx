import { ChevronLeft, ChevronRight, ChevronsLeft } from "lucide-react";

import { Button, IconButton } from "@/components/ui/button";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";

/**
 * The pages of a list: which rows these are of how many, and the way to the
 * others. `page` starts at 1. Draw it only when there is more than one page.
 */
export function Pager({
  page,
  perPage,
  total,
  atLeast = false,
  failed = false,
  onPage,
  label = "Pages",
  className,
}: {
  page: number;
  perPage: number;
  total: number;
  /** The count stopped at `total`: there are more, and the pages end there (#2272). */
  atLeast?: boolean;
  /** The page asked for did not load, and this one is still shown. */
  failed?: boolean;
  onPage: (page: number) => void;
  /** Names it, where a page has more than one. */
  label?: string;
  className?: string;
}) {
  const pageCount = Math.max(1, Math.ceil(total / perPage));
  const current = Math.min(Math.max(1, page), pageCount);
  const first = total === 0 ? 0 : (current - 1) * perPage + 1;
  const last = Math.min(current * perPage, total);

  return (
    <nav aria-label={label} className={cn("flex flex-wrap items-center gap-2", className)}>
      <span className="min-w-0 flex-1 text-muted-foreground tabular-nums max-md:basis-full">
        {sayCount(first)}&ndash;{sayCount(last)} of {atLeast && "more than "}{sayCount(total)}
      </span>
      {failed && <span role="alert" className="text-destructive max-md:basis-full">The next page could not be loaded. Try again.</span>}
      <IconButton label="First page" variant="outline" disabled={current <= 1} onClick={() => onPage(1)}><ChevronsLeft aria-hidden /></IconButton>
      <Button type="button" variant="outline" aria-label="Previous page" disabled={current <= 1} onClick={() => onPage(current - 1)}><ChevronLeft aria-hidden />Previous</Button>
      <Button type="button" variant="outline" aria-label="Next page" disabled={current >= pageCount} onClick={() => onPage(current + 1)}>Next<ChevronRight aria-hidden /></Button>
    </nav>
  );
}
