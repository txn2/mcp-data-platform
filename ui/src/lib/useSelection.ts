import * as React from "react";

/** The rows a person has chosen in a list, with the whole of each: they stay chosen when the list goes to another page. */
export function useSelection<R>(rows: R[], idOf: (row: R) => string) {
  const [chosen, setChosen] = React.useState<ReadonlyMap<string, R>>(new Map());
  const now = new Map(rows.map((row) => [idOf(row), row]));
  const itemOf = (id: string) => now.get(id) ?? chosen.get(id);
  const choose = (ids: Iterable<string>) => {
    const next = new Map<string, R>();
    for (const id of ids) {
      const item = itemOf(id);
      if (item !== undefined) next.set(id, item);
    }
    setChosen(next);
  };
  return {
    ids: new Set(chosen.keys()),
    onChange: choose,
    /** Chooses these, whether or not they are on the page. */
    onItems: (items: R[]) => setChosen(new Map(items.map((row) => [idOf(row), row]))),
    items: [...chosen.keys()].map((id) => itemOf(id)!),
    /** Takes out what is gone. */
    drop: (ids: string[]) => choose([...chosen.keys()].filter((id) => !ids.includes(id))),
    clear: () => setChosen(new Map()),
  };
}
