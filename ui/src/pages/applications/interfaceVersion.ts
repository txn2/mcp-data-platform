// The interface versions of an application a site works with. A site states them
// as limits that all have to hold, such as ">=2 <4".

const LIMIT = /^(>=|<=|>|<|=)?(\d+)$/;

interface Limits {
  from: number;
  to: number;
}

/** What one part allows: ">2" is 3 and all above it. */
const ALLOWS: Record<string, (n: number) => Limits> = {
  ">=": (n) => ({ from: n, to: Infinity }),
  ">": (n) => ({ from: n + 1, to: Infinity }),
  "<=": (n) => ({ from: 0, to: n }),
  "<": (n) => ({ from: 0, to: n - 1 }),
  "=": (n) => ({ from: n, to: n }),
};

/** The lowest and the highest version that a site works with. Nothing where it cannot be read. */
function limitsOf(range: string): Limits | null {
  const all: Limits = { from: 0, to: Infinity };
  for (const part of range.trim().split(/\s+/).filter(Boolean)) {
    const [, sign = "=", digits] = LIMIT.exec(part) ?? [];
    if (!digits) return null;
    const { from, to } = ALLOWS[sign]!(Number(digits));
    all.from = Math.max(all.from, from);
    all.to = Math.min(all.to, to);
  }
  return all;
}

/** Whether a release of the application at this version would be accepted. Version 0 states nothing, as does a site without limits. */
export function fits(range: string | undefined, version: number): boolean {
  if (!range?.trim() || version === 0) return true;
  const limits = limitsOf(range);
  return limits !== null && version >= limits.from && version <= limits.to;
}

/** ">=2 <4" is "2 to 3". */
export function sayRange(range: string): string {
  const limits = limitsOf(range);
  if (!limits || limits.from > limits.to) return range;
  const { from, to } = limits;
  if (from === to) return `${from}`;
  if (to === Infinity) return `${from} or later`;
  return from === 0 ? `${to} or earlier` : `${from} to ${to}`;
}
