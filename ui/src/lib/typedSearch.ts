// A search typed in the portal (#3251): the server matches every word as a
// whole word or the start of one, so the results stay while a word is typed.
// One letter would match nearly everything, so a search waits for two.

/** MIN_SEARCH_LETTERS is how many letters or digits a search waits for. */
export const MIN_SEARCH_LETTERS = 2;

/** TOO_SHORT is what a list says while the search holds fewer. */
export const TOO_SHORT = "Type at least two letters to search.";

/** TYPED_SEARCH_NOTE is how a ranked list says what its search matched. */
export const TYPED_SEARCH_NOTE =
  "Words that start with a word typed match too; a whole-word match ranks first.";

/** searchTooShort reports whether a non-empty search has too few letters or digits to run. */
export function searchTooShort(query: string): boolean {
  const q = query.trim();
  if (q === "") return false;
  return (q.match(/[\p{L}\p{N}]/gu)?.length ?? 0) < MIN_SEARCH_LETTERS;
}
