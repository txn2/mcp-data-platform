import type { ListedAutomation } from "@/api/automations/types";
import { sayWhen } from "@/lib/values";
import { HANDLER, saySchedule } from "../words";

const small = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

/** Everything that starts it, each as a part of one sentence. */
export function startsOf(a: Pick<ListedAutomation, "schedules" | "starts">): string[] {
  const schedules = a.schedules.map((s) => `${saySchedule(s)}${s.enabled ? "" : " (paused)"}`);
  const others = a.starts.filter((s) => s.type !== "schedule").map((s) => `${HANDLER[s.type].when}${s.on > 0 ? "" : " (off)"}`);
  return [...schedules, ...others, "Manually"];
}

/** "Every day at 6:00 AM, or manually" */
export const sayStarts = (a: Pick<ListedAutomation, "schedules" | "starts">): string => startsOf(a).map((t, i) => (i ? small(t) : t)).join(", or ");

/** "Next: Tomorrow at 6:00 AM" */
export const sayNext = ({ next_run_at: at }: Pick<ListedAutomation, "next_run_at">): string | undefined => (at && new Date(at).getTime() > Date.now() ? `Next: ${small(sayWhen(new Date(at)))}` : undefined);
