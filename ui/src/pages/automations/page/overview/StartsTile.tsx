import { Ban, CalendarClock, CirclePause, Play, type LucideIcon } from "lucide-react";

import type { ListedAutomation } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import { useHere } from "@/lib/scheduleHere";
import { capital } from "@/lib/scheduleWords";
import { plural, sayWhen } from "@/lib/values";
import { useSwitchSchedules } from "../../parts/useDoing";
import { dayAndTime } from "../../schedules/scheduleText";
import { HANDLER, saySchedule } from "../../words";
import { cannotStart } from "../standing";
import type { One } from "../useOne";
import { Tile } from "./Tile";

const paused = (a: ListedAutomation) => a.schedules.length > 0 && a.schedules.every((s) => !s.enabled);
const main = (a: ListedAutomation) => (a.schedules[0] ? saySchedule(a.schedules[0]) : a.starts[0] && HANDLER[a.starts[0].type].when);

/** What else starts it, after the one that is named. */
function others(a: ListedAutomation): string | undefined {
  const more = a.starts.filter((s) => s.type !== "schedule");
  const kinds = a.schedules.length > 0 ? more : more.slice(1);
  const n = Math.max(0, a.schedules.length - 1) + kinds.length;
  if (n === 0) return undefined;
  return n === 1 && kinds[0] ? `It also runs ${kinds[0].type === "integration" ? HANDLER.integration.when.toLowerCase() : HANDLER[kinds[0].type].when.replace(/^./, (c) => c.toLowerCase())}.` : `${plural(n, "other thing starts", "other things start")} it too.`;
}

function standing(a: ListedAutomation, here: ReturnType<typeof useHere>): { says?: string; icon: LucideIcon; title: string; planned?: boolean } {
  if (cannotStart(a)) return { says: "Not planned", icon: Ban, title: a.schedules.length ? "Next run" : "Starts" };
  if (paused(a)) return { says: a.schedules.length === 1 ? "The schedule is paused" : "The schedules are paused", icon: CirclePause, title: "Next run" };
  if (a.next_run_at) return { says: dayAndTime(new Date(a.next_run_at).getTime(), here), icon: CalendarClock, title: "Next run", planned: true };
  return { says: main(a), icon: HANDLER[a.starts[0]!.type].icon, title: "Starts" };
}

/** The way to what starts it, and to go on after a pause. */
function Buttons({ one: { row, writes, open } }: { one: One }) {
  const turn = useSwitchSchedules();
  const some = row.starts.length > 0;
  return (
    <>
      {paused(row) && !cannotStart(row) && <Button type="button" variant="outline" onClick={() => turn([row], true)}>Resume</Button>}
      {(some || writes) && <Button type="button" variant="outline" aria-label={some ? `${writes ? "Change…" : "Show"} what starts it` : "Add… something that starts it"} onClick={() => open("handlers")}>{some ? (writes ? "Change…" : "Show") : "Add…"}</Button>}
    </>
  );
}

/** When it runs next by itself, or that only a person starts it. */
export function StartsTile({ one }: { one: One }) {
  const { row, can, writes } = one;
  const here = useHere();
  const buttons = can && <Buttons one={one} />;
  if (row.starts.length === 0) return <Tile title="Starts" icon={Play} says="Only by hand" buttons={buttons}>{writes ? "Add a schedule, a form, an address or an event to start it automatically." : "Nothing starts it automatically."}</Tile>;
  const { says, icon, title, planned } = standing(row, here);
  const when = title === "Next run" && [planned && capital(sayWhen(new Date(row.next_run_at!))), main(row)].filter(Boolean).map((t) => `${t}.`).join(" ");
  return <Tile title={title} icon={icon} says={says} buttons={buttons}>{when && <p>{when}</p>}{others(row) && <p>{others(row)}</p>}</Tile>;
}
