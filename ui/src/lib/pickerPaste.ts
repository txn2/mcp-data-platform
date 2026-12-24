import { guesses, isSame, makes, tidy, type Missed, type PickItem, type PickSource } from "./picker";

interface Around {
  source: PickSource;
  /** What is on hand, with the reason on those that cannot be chosen. */
  items: PickItem[];
  value: string[];
  refuse?: (item: PickItem) => string;
  /** What is wrong with these together, or "". */
  wrong: (ids: string[], items: PickItem[]) => string;
}

const bestSame = (items: PickItem[], text: string) => {
  const same = items.filter((i) => isSame(i, text));
  return same.find((i) => !i.reason) ?? same[0];
};

async function lookUp(text: string, { source, items }: Around): Promise<{ item?: PickItem; failed?: boolean }> {
  const here = bestSame(items, text);
  if (here) return { item: here };
  const made = makes(source, text) ?? undefined;
  if (!source.search) return { item: made };
  try {
    const { items: there } = await source.search(text, new AbortController().signal);
    return { item: bestSame(there, text) ?? made };
  } catch {
    return { item: made, failed: true };
  }
}

function whyMissing(source: PickSource, failed?: boolean): string {
  if (failed) return "Could not be looked up";
  return source.onSearch ? "Not looked up yet" : "Not found";
}

/** Looks up each of several values, and sorts out which can be added. */
export async function takeSeveral(parts: string[], around: Around): Promise<{ ids: string[]; fresh: PickItem[]; had: number; missed: Missed[] }> {
  const found = await Promise.all(parts.map((p) => lookUp(tidy(p), around)));
  const ids = [...around.value];
  const fresh: PickItem[] = [];
  const missed: Missed[] = [];
  let had = 0;
  found.forEach(({ item, failed }, i) => {
    const text = parts[i]!;
    if (!item) missed.push({ text, why: whyMissing(around.source, failed), guess: guesses(around.items, text)[0], look: true });
    else if (ids.includes(item.id)) had++;
    else {
      const why = item.reason || around.refuse?.(item) || (around.wrong([...ids, item.id], [...fresh, item]) && "Over the limit");
      if (why) missed.push({ text, why, look: false });
      else {
        ids.push(item.id);
        fresh.push(item);
      }
    }
  });
  return { ids, fresh, had, missed };
}

/** The one thing a typed text can only mean, or nothing. */
export function onlyMeaning(source: PickSource, items: PickItem[], text: string): PickItem | null {
  const same = items.filter((i) => isSame(i, text));
  if (same.length === 1 && !same[0]!.reason) return same[0]!;
  return same.length ? null : (source.accept?.(text) ?? null);
}
