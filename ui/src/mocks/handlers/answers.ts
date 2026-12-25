import { HttpResponse } from "msw";

// What the mock routes of people, personas, keys and secrets answer alike.

export const problem = (status: number, detail: string, more: object = {}) =>
  HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });

/** localStorage["mock-persona"] = "no-database" is an administrator of a server without one. */
export const noDatabase = () => globalThis.localStorage?.getItem("mock-persona") === "no-database";

/** A save based on an older version is refused, with who saved since. */
export function stale(request: Request, version: string | number, by: string) {
  const based = request.headers.get("If-Match")?.replace(/"/g, "");
  return !based || based === String(version) ? undefined : changedBy(by);
}

/** Says that somebody saved something else since it was read. */
export function changedBy(by: string) {
  return problem(409, `this was changed by ${by} since you opened it`, { type: "urn:mcp-data-platform:problem:changed-since", changed_by: by, changed_at: new Date().toISOString() });
}

export const LAST_USED: Record<string, string> = { "24h": "Last 24 hours", "7d": "Last 7 days", "30d": "Last 30 days", "90d": "Last 90 days", older: "Longer ago", never: "Never", unknown: "Not known" };

const DAY = 86_400_000;
/** The value of the filter "last used" that a moment falls under. */
export function lastUsed(at?: string): string {
  if (!at) return "never";
  const days = (Date.now() - new Date(at).getTime()) / DAY;
  if (days < 7) return "7d";
  if (days < 30) return "30d";
  return days < 90 ? "90d" : "older";
}

/** One action on many: `each` does it to one and says why not. */
export function bulkAnswer({ action, ids }: { action: string; ids: string[] }, each: (id: string) => string | undefined) {
  const applied: string[] = [];
  const skipped: { id: string; reason: string }[] = [];
  ids.forEach((id) => {
    const reason = each(id);
    if (reason) skipped.push({ id, reason });
    else applied.push(id);
  });
  return HttpResponse.json({ action, requested: ids.length, applied, skipped });
}
