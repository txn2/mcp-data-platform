import type { Compared, Leftover, MissingTable, Removal } from "@/api/tables/reconcile";

/** Something that can be removed: a table that is left over, or an entry of the list. */
export interface Item {
  /** One for the page: the name of a leftover table may be that of an entry too. */
  id: string;
  name: string;
  removal: Removal;
}

export const leftoverId = ({ table }: Leftover) => `drop:${table}`;
export const missingId = ({ registration }: MissingTable) => `forget:${registration.id}`;

export function itemsOf({ orphans, missing }: Pick<Compared, "orphans" | "missing">): Item[] {
  return [
    ...orphans.filter((o) => o.provable).map((o): Item => ({ id: leftoverId(o), name: o.table, removal: { action: "drop", table: o.table } })),
    ...missing.filter((m) => m.provable).map((m): Item => ({ id: missingId(m), name: m.registration.table, removal: { action: "forget", registration_id: m.registration.id } })),
  ];
}
