import { useMemo } from "react";
import { Workflow } from "lucide-react";

import { findAutomations } from "@/api/automations/list";
import type { HandlerSettings, HandlersOf, OfHandler } from "@/api/automations/of";
import type { FullAutomation, Param } from "@/api/automations/one";
import type { ListedAutomation, NamedAutomation } from "@/api/automations/types";
import { homeZone } from "@/lib/fieldTime";
import type { PickItem, PickSource } from "@/lib/picker";
import { DAY, dayNumber, nextRuns, readCron, startOfDay } from "@/lib/scheduleCron";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { environmentOf } from "../ofHandlers/forms/HandlerWindow";
import { nameOf as questionOf, sayDay, sayValue, startValues, toSend, type Values } from "../run/values";
import { quoted, saySchedule, titleOf } from "../words";

// What the sheet for a schedule holds, and what it sends.

export type Of = Pick<NamedAutomation, "id" | "name" | "display_name">;

export interface Draft {
  cron: string;
  zone: string;
  /** "" for no last day. */
  ends: string;
  ending: "never" | "after";
  environment: string;
  values: Values;
}

const itemOf = (a: ListedAutomation, me: string): PickItem => ({ id: a.id, name: titleOf(a), detail: a.schedules.length ? `${plural(a.schedules.length, "schedule")} now` : "No schedule yet", group: a.owner === me ? "Yours" : "Of other people", icon: Workflow });

/** The automations that the reader may give a schedule. */
export function useCandidates(): PickSource {
  const me = useAuthStore((s) => s.user?.email ?? "");
  return useMemo(() => ({
    word: ["automation", "automations"],
    placeholder: "Search automations",
    search: async (q, signal) => {
      const { items, total } = await findAutomations(q, signal);
      const own = items.filter((a) => a.can_change && !a.library).map((a) => itemOf(a, me));
      return { items: own.sort((a, b) => Number(b.group === "Yours") - Number(a.group === "Yours")), total: Math.max(own.length, total - (items.length - own.length)) };
    },
  }), [me]);
}

export interface About {
  full: FullAutomation;
  of: HandlersOf;
}

/** What is wrong with a last day, or "". */
export function lastDayProblem(day: string, { cron, zone }: Draft): string {
  const at = Math.round(Date.parse(day) / DAY);
  if (at < dayNumber(Date.now(), zone)) return "Choose today or a later day.";
  const read = readCron(cron, { lastDay: true });
  if ("error" in read) return "";
  const [first] = nextRuns(read, zone, Date.now(), 1);
  return first && first.at < startOfDay(at + 1, zone) ? "" : "There is no run before the end of this day. Choose a later one.";
}

const zoneOf = (timezone: string | undefined) => (!timezone || timezone === "Local" ? "UTC" : timezone);

const newDraft = ({ full, of }: About): Draft => ({ cron: "0 7 * * 1", zone: homeZone(), ends: "", ending: "never", environment: environmentOf(of.environments), values: startValues(full.contract.params, {}, true) });

const draftOf = ({ full }: About, { cron = "", timezone, ends_on: ends = "", environment = "", args }: OfHandler): Draft => ({ cron, zone: zoneOf(timezone), ends, ending: ends ? "after" : "never", environment, values: startValues(full.contract.params, args) });

export const startOf = (about: About, now?: OfHandler): Draft => (now ? draftOf(about, now) : newDraft(about));

export const settingsOf = (d: Draft, { full, of }: About) => ({
  cron: d.cron,
  timezone: d.zone,
  ends_on: d.ending === "after" ? d.ends : "",
  args: toSend(full.contract.params, d.values),
  ...(of.environments.length > 0 && { environment: d.environment }),
});

/** Why nobody can put this automation on a schedule, or "". */
export function whyNever({ full, of }: About): string {
  const bound = full.contract.params?.find((p) => p.bind && p.required);
  if (bound) return `${quoted(questionOf(bound))} comes from the sign-in of the person who runs it, and a schedule has no person. ${full.owned ? "You" : "The owner"} can run it by hand.`;
  const offer = of.add.find((o) => o.kind === "schedule");
  return offer && !offer.allowed ? (offer.reason ?? "") : "";
}

export const quotedName = ({ full }: About) => quoted(titleOf(full.contract), 40);
const endsOf = (h: OfHandler) => (h.ends_on ? sayDay(h.ends_on) : "Never");
export const backTo = (h: OfHandler): HandlerSettings => ({ cron: h.cron, timezone: h.timezone, ends_on: h.ends_on ?? "", args: h.args ?? {}, ...(h.environment && { environment: h.environment }) });

/** What somebody else changed meanwhile, as they left it. */
export function differencesOf(params: Param[] = []) {
  const values = (h: OfHandler) => params.map((p) => `${questionOf(p)}: ${sayValue(h.args?.[p.name], p.type)}`).join(", ");
  const parts: [string, (h: OfHandler) => string][] = [["Schedule", (h) => saySchedule({ cron_spec: h.cron ?? "", timezone: h.timezone ?? "UTC" })], ["Ends", endsOf], ["Environment", (h) => h.environment ?? "None"], ["Values", values]];
  return (was: OfHandler, theirs: OfHandler) => parts.filter(([, say]) => say(was) !== say(theirs)).map(([label, say]) => ({ label, theirs: say(theirs) }));
}
