import { compareOrdinal } from "@/lib/sortByName";

// What a connection save said about its config's keys (#3248): the keys a
// refusal names as missing, the keys the kind does not read, and the key one
// was most likely meant as. Names only: no value from the config is shown.

// missingKeys is each key a refusal names as "<key> is required", in order.
export function missingKeys(detail: string): string[] {
  const out: string[] = [];
  for (const m of detail.matchAll(/\b([a-z][a-z0-9_]*) is required/g)) {
    const key = m[1] ?? "";
    if (key && !out.includes(key)) out.push(key);
  }
  return out;
}

// unknownKeys is each key of config the kind's schema does not name, sorted;
// none while the schema is not known.
export function unknownKeys(config: Record<string, unknown>, properties: string[] | undefined): string[] {
  if (!properties || properties.length === 0) return [];
  return Object.keys(config).filter((k) => !properties.includes(k)).sort(compareOrdinal);
}

const squash = (s: string) => s.toLowerCase().replace(/[_-]/g, "");

function editDistance(a: string, b: string): number {
  let prev: number[] = Array.from({ length: b.length + 1 }, (_, j) => j);
  for (let i = 1; i <= a.length; i++) {
    const cur: number[] = [i];
    for (let j = 1; j <= b.length; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      cur[j] = Math.min((prev[j] ?? 0) + 1, (cur[j - 1] ?? 0) + 1, (prev[j - 1] ?? 0) + cost);
    }
    prev = cur;
  }
  return prev[b.length] ?? 0;
}

// nearestKey is the schema key an unknown one was likely meant as, the same
// rule the server's warning uses: at most two edits apart once case, "_" and
// "-" are set aside.
export function nearestKey(key: string, properties: string[] | undefined): string {
  let best = "";
  let bestDist = 3;
  for (const name of [...(properties ?? [])].sort(compareOrdinal)) {
    const d = editDistance(squash(key), squash(name));
    if (d < bestDist) {
      best = name;
      bestDist = d;
    }
  }
  return best;
}

// schemaRoute is the route that lists what a kind's config takes.
export const schemaRoute = (kind: string) => `GET /api/v1/admin/connection-kinds/${kind}`;
