import type { RangeKey, TimeRange } from "@/lib/chartTime";
import { readDays, writeDays } from "@/lib/list";

// The time and the environment of the numbers stand in the address, so that a
// link shows the same numbers.

export const OFFERED: RangeKey[] = ["1h", "24h", "7d", "30d"];

const split = (location: string) => {
  const [, route = "", search = ""] = /^([^?#]*)(?:\?([^#]*))?/.exec(location) ?? [];
  return { route, query: new URLSearchParams(search) };
};

export function readTraffic(location: string): { range: TimeRange; environment: string } {
  const { query } = split(location);
  const at = query.get("at") ?? undefined;
  const days = readDays(at);
  const key = OFFERED.find((k) => k === at) ?? "24h";
  return { range: days?.from && days.to ? { key: "own", ...days } : { key }, environment: query.get("environment") ?? "" };
}

export function writeTraffic(location: string, { range, environment }: { range: TimeRange; environment: string }): string {
  const { route, query } = split(location);
  const at = range.key === "own" ? writeDays(range.from, range.to)[0]! : range.key;
  if (at === "24h") query.delete("at");
  else query.set("at", at);
  if (environment) query.set("environment", environment);
  else query.delete("environment");
  const text = query.toString();
  return text ? `${route}?${text}` : route;
}
