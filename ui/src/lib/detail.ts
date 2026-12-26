// Changing one fact about a thing where it is read (#3275).

/**
 * Thrown by a save when somebody else changed the same fact meanwhile. Both
 * values are then shown, and the person chooses.
 */
export class ChangedMeanwhile<V> extends Error {
  constructor(
    readonly theirs: V,
    readonly by: string,
  ) {
    super(`${by} changed this in the meantime`);
    this.name = "ChangedMeanwhile";
  }
}

export const sameValue = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);

/** Text, or a list, with nothing in it. */
export const isBlankValue = (value: unknown): boolean => {
  if (value === null || value === undefined) return true;
  if (typeof value === "string") return value.trim() === "";
  return Array.isArray(value) && value.length === 0;
};

/** What went wrong with a save, said so that the person knows their text is safe. */
export const saySaveFailed = (err: unknown): string => {
  const why = err instanceof Error && err.message ? err.message.replace(/[.\s]+$/, "") : "the connection was lost";
  return `Your changes could not be saved: ${why}. Your entries are kept.`;
};
