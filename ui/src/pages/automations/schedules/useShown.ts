import type { Span } from "@/api/automations/schedules";
import { dayNumber } from "@/lib/scheduleCron";
import type { Here } from "@/lib/scheduleWords";
import { useParams } from "../parts/useParams";
import type { Navigate } from "../words";
import { dayId, dayOf } from "./scheduleText";
import { FIRST_DAY, LAST_DAY, SPANS } from "./spans";
import type { Shown } from "./Timeline";

/** What the page keeps in its address beside the list: the layout and the time. */
export function useShown(currentPath: string, onNavigate: Navigate, here: Here) {
  const { get, set } = useParams(currentPath, onNavigate);
  const by = (Object.keys(SPANS) as Span[]).find((s) => s === get("time")) ?? "day";
  const from = get("from") ?? "";
  const day = from >= FIRST_DAY && from <= LAST_DAY && !Number.isNaN(dayOf(from)) ? dayOf(from) : dayNumber(here.now, here.zone);
  const shown: Shown = {
    by,
    day,
    onShow: (change) => set({ ...(change.by && { time: change.by === "day" ? null : change.by }), ...(change.day && { from: change.day === dayId(dayNumber(here.now, here.zone)) ? null : change.day }) }),
  };
  return { asList: get("as") === "list", onList: (on: boolean) => set({ as: on ? "list" : null }), shown };
}
