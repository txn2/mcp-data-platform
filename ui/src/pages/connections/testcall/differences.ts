// What the transforms made of an answer, value by value (#3464).

export interface Difference {
  /** "phone in row 1", "body.customer.phone" */
  where: string;
  says: string;
}

const isGroup = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === "object";

const plain = (path: string): string => {
  const [, row, column] = /^rows\.(\d+)\.(.+)$/.exec(path) ?? [];
  return row ? `${column} in row ${Number(row) + 1}` : path;
};

const say = (value: unknown): string => {
  const text = isGroup(value) ? JSON.stringify(value) : String(value);
  return text.length > 80 ? `${text.slice(0, 79)}…` : text;
};

function sayChange(before: unknown, after: unknown): string {
  if (before === undefined) return `is added: ${say(after)}`;
  return after === undefined ? "is removed" : `changes from ${say(before)} to ${say(after)}`;
}

/** Every value that is not the same in both. */
export function differencesOf(before: unknown, after: unknown, path = ""): Difference[] {
  if (isGroup(before) && isGroup(after)) {
    return [...new Set([...Object.keys(before), ...Object.keys(after)])].flatMap((k) => differencesOf(before[k], after[k], path ? `${path}.${k}` : k));
  }
  return before === after ? [] : [{ where: plain(path) || "The answer", says: sayChange(before, after) }];
}
