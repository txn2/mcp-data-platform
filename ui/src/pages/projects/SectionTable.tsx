import { ChevronDown, ChevronRight, type LucideIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { TableHead } from "@/components/ui/table";

// The parts every section on a project's Overview is made of: its header,
// with the control that collapses it, and a heading that sorts by its column.

/** SectionHeader is a section's title and count, with its kind's icon, the collapse control and its actions. */
export function SectionHeader({
  id,
  kind = "",
  title,
  count,
  icon: Icon,
  collapsed,
  onToggle,
  list,
  onNavigate,
  onLink,
  linkLabel = "Link",
}: {
  id: string;
  /** Names the icon for a test to find. */
  kind?: string;
  title: string;
  count: number;
  icon?: LucideIcon;
  collapsed: boolean;
  onToggle?: () => void;
  list?: { label: string; path: string };
  onNavigate: (path: string) => void;
  onLink?: () => void;
  linkLabel?: string;
}) {
  return (
    <div className={`flex items-center gap-2 py-2 pr-4 ${onToggle ? "pl-2" : "pl-4"} ${collapsed ? "" : "border-b"}`}>
      {onToggle && <SectionToggle title={title} body={`${id}-body`} collapsed={collapsed} onToggle={onToggle} />}
      {Icon && <Icon className="size-[18px] shrink-0" aria-hidden data-testid={`section-icon-${kind}`} />}
      <h2 id={id} className="text-[15px] font-semibold">
        {title} <span className="text-xs font-normal text-muted-foreground">{count}</span>
      </h2>
      <span className="ml-auto flex items-center gap-1">
        {list && (
          <Button variant="ghost" size="sm" onClick={() => onNavigate(list.path)}>
            See in {list.label}
          </Button>
        )}
        {onLink && (
          <Button variant="ghost" size="sm" onClick={onLink}>
            {linkLabel}
          </Button>
        )}
      </span>
    </div>
  );
}

/** SectionToggle opens and collapses a section (#3000). */
function SectionToggle({ title, body, collapsed, onToggle }: { title: string; body: string; collapsed: boolean; onToggle: () => void }) {
  const Chevron = collapsed ? ChevronRight : ChevronDown;
  return (
    <Button variant="ghost" size="sm" className="h-8 px-1.5" aria-expanded={!collapsed} aria-controls={body} aria-label={`${collapsed ? "Open" : "Collapse"} ${title}`} onClick={onToggle}>
      <Chevron className="size-4" aria-hidden />
    </Button>
  );
}

/** SortState is the column a section is sorted by, -1 for the name, and which way. */
export interface SortState {
  col: number;
  asc: boolean;
}

/** SortHead is a column heading: choosing it sorts by the column, and choosing it again reverses the order. */
export function SortHead({ label, col, sort, onSort }: { label: string; col: number; sort: SortState; onSort: (s: SortState) => void }) {
  const on = sort.col === col;
  return (
    <TableHead aria-sort={on ? (sort.asc ? "ascending" : "descending") : "none"}>
      <button type="button" className="font-medium hover:underline" onClick={() => onSort({ col, asc: on ? !sort.asc : true })}>
        {label}
        {on ? (sort.asc ? " ↑" : " ↓") : ""}
      </button>
    </TableHead>
  );
}
