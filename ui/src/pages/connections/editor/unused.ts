import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { knownSettings } from "../settingNames";

const plain = (key: string) => key.toLowerCase().replace(/[_-]/g, "");

/** How many letters have to change to make one word of the other. */
function distance(a: string, b: string): number {
  let row = Array.from({ length: b.length + 1 }, (_, i) => i);
  for (let i = 1; i <= a.length; i += 1) {
    const next = [i];
    for (let j = 1; j <= b.length; j += 1) {
      const same = a[i - 1] === b[j - 1] ? 0 : 1;
      next[j] = Math.min((row[j] ?? 0) + 1, (next[j - 1] ?? 0) + 1, (row[j - 1] ?? 0) + same);
    }
    row = next;
  }
  return row[b.length] ?? 0;
}

const CLOSE = 2;

/** The setting that was probably meant by a key nothing reads, or "". One that is spelled right was meant as it is. */
export function probablyMeant(kind: ConnectionKind, key: string): string {
  const known = knownSettings(kind);
  if (known.includes(key)) return "";
  const [best] = known.map((k) => ({ k, far: distance(plain(key), plain(k)) })).filter((x) => x.far <= CLOSE).sort((a, b) => a.far - b.far);
  return best?.k ?? "";
}
