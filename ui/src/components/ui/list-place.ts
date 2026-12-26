type Within = boolean | "tab" | "bar" | undefined;

/** From this width a list under tabs has its search, filters, views and buttons in one row. */
const ONE_ROW = 960;

export const underTabs = (within: Within) => within === "tab" || within === "bar";

/** How the list is laid out. An empty one under a tab has nothing to lay out or link to, so its buttons take no line. */
export function layoutOf({ within, folds, more }: { within?: Within; folds?: unknown; more?: unknown[] }, { none, phone, width }: { none: boolean; phone: boolean; width: number }) {
  return {
    oneRow: !none && !phone && !folds && width >= ONE_ROW && underTabs(within),
    bare: none && within === "tab" && !more?.length,
  };
}

/** The line of the count keeps its height while the count is read, except where nothing will stand there. */
export const COUNT_ROOM = { true: "", false: "min-h-[1.45em]" };
