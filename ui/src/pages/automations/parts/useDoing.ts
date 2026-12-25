import { bulkHandlers, useAutomationsChanged, useBulk } from "@/api/automations/list";
import type { ListedAutomation } from "@/api/automations/types";
import { toastWithUndo, type BulkResult } from "@/api/changes";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { DROPPED, quoted, titleOf, whyNot } from "../words";

type Switched = Pick<ListedAutomation, "id" | "name" | "display_name" | "schedules" | "can_change">;

const which = (list: Switched[], on: boolean) => list.filter((a) => a.can_change).flatMap((a) => a.schedules.filter((s) => s.enabled !== on).map((s) => s.id));

function nothing(list: Switched[], on: boolean): string {
  const doing = on ? "resume" : "pause";
  if (list.some((a) => a.schedules.length > 0) && list.every((a) => !a.can_change)) return `Nothing was changed. Only the owner or an administrator can ${doing} ${list.length === 1 ? "this schedule" : "these schedules"}.`;
  return on ? "None of the selected automations has a paused schedule." : "None of the selected automations has a schedule that is on.";
}

function done(list: Switched[], on: boolean, { applied, skipped }: BulkResult): string {
  const changed = list.filter((a) => a.schedules.some((s) => applied.includes(s.id)));
  const rest = list.length - changed.length;
  const first = list.length === 1 && changed[0] ? `The schedule of ${quoted(titleOf(changed[0]), 40)} is ${on ? "on again" : "paused"}` : `${plural(changed.length, "automation")} ${on ? "resumed" : "paused"}`;
  const why = skipped[0] ? ` ${skipped.length === 1 ? "One schedule was" : `${skipped.length} schedules were`} not changed: ${skipped[0].reason}.` : "";
  return `${first}${rest > 0 ? `. ${plural(rest, "other")} ${rest === 1 ? "was" : "were"} not changed.` : ""}${why ? `.${why}` : ""}`;
}

/** Pausing and resuming the schedules of automations, with a way back. */
export function useSwitchSchedules() {
  const work = useBulk();
  const after = useAutomationsChanged();
  return (list: Switched[], on: boolean) => {
    const ids = which(list, on);
    if (ids.length === 0) return toast({ text: nothing(list, on) });
    work.mutate(() => bulkHandlers(on ? "enable" : "disable", ids), {
      onSuccess: (result) => toastWithUndo(done(list, on, result), result.applied.length ? () => bulkHandlers(on ? "disable" : "enable", result.applied) : undefined, after),
      onError: (err) => toast({ text: `Nothing was changed. ${whyNot(err) || DROPPED}` }),
    });
  };
}
