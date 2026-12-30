import type { AttributeGroup, RowAttribute } from "@/api/portal/hooks/attributes";
import type { ListColumn } from "@/components/ui/list-columns";
import { termColumns } from "./termList";

// What lists and boards of work items show of attributes (#3711).

interface Shows {
  shown?: RowAttribute[];
}

/** A column for each attribute that lists show, in a list of work items. */
export const workColumns = <R extends Shows>(groups: AttributeGroup[] = []): ListColumn<R>[] => termColumns<R>(groups, "work_item", { hidden: false, of: (row) => row.shown });

/** Those of them that any of the items holds a value for. */
export function columnsInUse<R extends Shows>(groups: AttributeGroup[] | undefined, items: R[]): ListColumn<R>[] {
  const held = new Set(items.flatMap((x) => (x.shown ?? []).map((a) => a.filter)));
  return workColumns<R>(groups).filter((c) => held.has(c.id));
}

/** "Priority: High · Department: Web" */
export const sayShown = <R extends Shows>(columns: ListColumn<R>[], item: R): string =>
  columns.filter((c) => item.shown?.some((a) => a.filter === c.id && a.values.length > 0)).map((c) => `${c.label}: ${c.text(item)}`).join(" · ");
