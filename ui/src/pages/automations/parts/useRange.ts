import { readDays, writeDays } from "@/lib/list";
import type { RangeKey, TimeRange } from "@/lib/chartTime";
import type { Navigate } from "../words";
import { useParams } from "./useParams";

/** The time that figures are of, kept in the address as the server takes it. */
export function useRange(currentPath: string, onNavigate: Navigate, offered: readonly RangeKey[], usual: RangeKey) {
  const { get, set } = useParams(currentPath, onNavigate);
  const text = get("at") ?? "";
  const key = offered.find((k) => k === text);
  const days = readDays(text);
  const range: TimeRange = !key && days?.from && days.to ? { key: "own", ...days } : { key: key ?? usual };
  const at = range.key === "own" ? writeDays(range.from, range.to)[0]! : range.key;
  const onRange = (next: TimeRange) => {
    const to = next.key === "own" ? writeDays(next.from, next.to)[0]! : next.key;
    set({ at: to === usual ? null : to });
  };
  return { range, at, onRange };
}
