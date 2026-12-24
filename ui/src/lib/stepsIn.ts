/**
 * The way from one row of a list to the one before and after it. A row that has
 * left the list, as a list that reloads can lose one, has neither.
 */
export function stepsIn(ids: readonly string[], id: string, open: (id: string) => void) {
  const at = ids.indexOf(id);
  if (at < 0) return undefined;
  return {
    at,
    total: ids.length,
    onStep: (by: 1 | -1) => {
      const next = ids[at + by];
      if (next !== undefined) open(next);
    },
  };
}
