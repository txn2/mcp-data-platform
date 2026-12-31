import type { ReactNode } from "react";

import type { Recipients } from "@/api/admin/hooks/settingSections";
import { SwitchField } from "@/components/ui/choice-field";
import { DurationField, NumberField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { When } from "@/components/ui/values";
import type { Risk } from "@/lib/settings";
import { sayCount } from "@/lib/values";
import { GoTo, Opens } from "../section/go";
import type { SectionPlan } from "../section/meet";
import { Named } from "../section/Named";
import { DAY, HOUR, none, sayTime, some, toldOf, type Told } from "../section/say";
import { Beside, Lines, Section } from "../section/Section";
import { ToldNow } from "../section/ToldNow";
import { nobodyRisk, useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";

// Two queues of things that wait for a person are watched the same way:
// requests for approval (#3510) and suggestions for the knowledge (#3512).

interface Settings {
  enabled?: boolean;
  pending_threshold?: number;
  oldest_pending_days?: number;
  cooldown_hours?: number;
  recipients?: Recipients;
  /** Of requests that wait on one person (#3710). */
  remind_person_days?: number;
  show_others_days?: number;
}

interface Form extends Told {
  enabled: boolean;
  /** Null is any number. */
  pending_threshold: number | null;
  /** In seconds. Null is any time. */
  oldest_pending_days: number | null;
  cooldown_hours: number | null;
  remind_person_days: number | null;
  show_others_days: number | null;
}

export interface WaitingItem {
  id: string;
  name: string;
  at: string;
  by?: string;
  from?: string;
}

interface Queue {
  waiting: number;
  oldest_at?: string;
  first: WaitingItem[];
}

export interface QueueWords {
  id: string;
  path: string;
  title: string;
  about: string;
  /** The page of the queue, and its name on the button. */
  page: string;
  open: string;
  switch: string;
  /** "Number of requests waiting" */
  many: string;
  /** The usual age, for the example. */
  days: number;
  /** What it means when nobody is told. */
  stop: string;
  toItem: (id: string) => string;
  /** Some of them wait on one person, who is reminded apart. */
  onPeople?: boolean;
}

const sayMany = (n: number | null) => (n === null ? "any number" : `${sayCount(n)} or more`);

function risksOf(stop: string, was: Form, now: Form): Risk[] {
  if (!now.enabled) return was.enabled ? [{ title: "Turn off reminders?", text: stop, act: "Turn off" }] : [];
  const noLimit = now.pending_threshold === null && now.oldest_pending_days === null;
  const hadLimit = was.pending_threshold !== null || was.oldest_pending_days !== null;
  return [...nobodyRisk(was, now, stop), ...(noLimit && hadLimit ? [{ title: "Save without a limit?", text: "Both limits are empty, so no reminders are sent.", act: "Save anyway" }] : [])];
}

/** What the two periods of a person are before somebody changes them. A server of v1.201.0 does not answer with them. */
const AT_FIRST = { remind: 2, others: 5 };

export const queuePlan = (w: QueueWords): SectionPlan<Settings, Form, Queue> => ({
  id: w.id,
  path: w.path,
  fields: [
    { id: "enabled", label: w.switch },
    { id: "pending_threshold", label: w.many, say: sayMany },
    { id: "oldest_pending_days", label: "Waiting longer than", say: (n: number | null) => sayTime(n, "any time") },
    { id: "cooldown_hours", label: "Remind again after", say: (n: number | null) => sayTime(n) },
    ...(w.onPeople ? [{ id: "remind_person_days" as const, label: "Remind them after", say: (n: number | null) => sayTime(n, "never") }, { id: "show_others_days" as const, label: "Show to all administrators after", say: (n: number | null) => sayTime(n, "never") }] : []),
  ],
  read: (s) => ({
    ...toldOf(s),
    enabled: Boolean(s.enabled),
    pending_threshold: some(s.pending_threshold),
    oldest_pending_days: some(s.oldest_pending_days, DAY),
    cooldown_hours: some(s.cooldown_hours, HOUR),
    remind_person_days: some(s.remind_person_days ?? AT_FIRST.remind, DAY),
    show_others_days: some(s.show_others_days ?? AT_FIRST.others, DAY),
  }),
  write: ({ remind_person_days, show_others_days, ...f }) => ({
    ...f, pending_threshold: none(f.pending_threshold), oldest_pending_days: none(f.oldest_pending_days, DAY), cooldown_hours: none(f.cooldown_hours, HOUR),
    ...(w.onPeople && { remind_person_days: none(remind_person_days, DAY), show_others_days: none(show_others_days, DAY) }),
  }),
  risks: (was, now) => risksOf(w.stop, was, now),
});

/** What is true of the section now that a person should know first. */
function troubleOf(was: Form | undefined, form: Form | undefined, nobody: boolean, still: boolean): ReactNode {
  if (!was?.enabled || !form?.enabled) return undefined;
  if (form.pending_threshold === null && form.oldest_pending_days === null) return <><b>Reminders are on, but both limits are empty.</b> No reminders are sent.</>;
  return nobody && <><b>Reminders are on, but there are no recipients.</b>{!still && " Add recipients below."}</>;
}

export function QueueAlert({ words: w, plan }: { words: QueueWords; plan: SectionPlan<Settings, Form, Queue> }) {
  const s = useAlert(plan);
  const off = s.was !== undefined && s.form !== undefined && !s.was.enabled && !s.form.enabled;
  return (
    <Section
      of={s}
      title={w.title}
      about={w.about}
      actions={<GoTo to={w.page} variant="outline">{w.open}</GoTo>}
      note={off && <><b>Turned off.</b> {w.stop}</>}
      trouble={troubleOf(s.was, s.form, s.nobody, Boolean(s.section.still))}
      side={<><ToldNow {...s.toldNow} off={!s.form?.enabled} /><Waiting facts={s.facts} failed={s.factsFailed} toItem={w.toItem} /></>}
    >
      {() => (
        <>
          <SettingsGroup>
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help="Checked once an hour. A reminder is sent when either limit is reached." />
            </Setting>
          </SettingsGroup>
          <SettingsGroup title="When to send reminders">
            <Setting {...s.setting("pending_threshold")} now={sayWaiting(s.facts)}>
              <NumberField {...s.on("pending_threshold")} min={1} max={1_000_000} unit="or more" empty="Any number" example="20" help="Leave empty to ignore the number." />
            </Setting>
            <Setting {...s.setting("oldest_pending_days")}>
              <DurationField {...s.on("oldest_pending_days")} min={DAY} max={3650 * DAY} units={["d"]} empty="Any time" example={`${w.days} days`} help="Leave empty to ignore the waiting time." />
              {s.facts?.oldest_at && <span className="text-xs text-muted-foreground">Oldest: <When at={s.facts.oldest_at} />.</span>}
            </Setting>
            <Setting {...s.setting("cooldown_hours")}>
              <DurationField {...s.on("cooldown_hours")} required min={HOUR} max={30 * DAY} units={["h", "d"]} example="1 day" help="Sent again after this time if a limit is still reached. If the number drops and rises again, a reminder is sent at the next check." />
            </Setting>
          </SettingsGroup>
          <WhoIsTold {...s.who()} kind={w.title} />
          {w.onPeople && (
            <SettingsGroup title="Requests that wait on one person">
              <Setting {...s.setting("remind_person_days")}>
                <DurationField {...s.on("remind_person_days")} min={DAY} max={365 * DAY} units={["d"]} empty="Never" example="2 days" help="The person is reminded once." />
              </Setting>
              <Setting {...s.setting("show_others_days")}>
                <DurationField {...s.on("show_others_days")} min={DAY} max={365 * DAY} units={["d"]} empty="Never" example="5 days" help="The request then also appears under Administrator requests, with the name of the person." />
              </Setting>
            </SettingsGroup>
          )}
        </>
      )}
    </Section>
  );
}

const sayWaiting = (q: Queue | undefined) => {
  if (!q) return undefined;
  if (q.waiting === 0) return "None are waiting now.";
  return `${sayCount(q.waiting)} waiting now.`;
};

const FIRST = 3;

/** Who or what asked, and when. */
function From({ item }: { item: WaitingItem }) {
  if (item.from) return <>From {item.from}, <When at={item.at} /></>;
  if (item.by) return <>Requested by <Named email={item.by} />, <When at={item.at} /></>;
  return <When at={item.at} />;
}

function Waiting({ facts, failed, toItem }: { facts?: Queue; failed: boolean; toItem: (id: string) => string }) {
  const { waiting = 0 } = facts ?? {};
  const first = (facts?.first ?? []).slice(0, FIRST);
  return (
    <Beside title="Waiting now" failed={failed}>
      {waiting === 0 && <p>None.</p>}
      <Lines label="Waiting longest" lines={first.map((i) => ({ id: i.id, title: <Opens to={toItem(i.id)}>{i.name}</Opens>, text: <From item={i} /> }))} />
      {waiting > first.length && first.length > 0 && <p className="text-xs text-muted-foreground">{first.length === 1 ? "The oldest" : `The ${first.length} oldest`} of {sayCount(waiting)}.</p>}
    </Beside>
  );
}
