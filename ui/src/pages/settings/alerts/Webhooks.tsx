import type { Recipients } from "@/api/admin/hooks/settingSections";
import { DurationField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { compareNames } from "@/lib/sortByName";
import { GoTo } from "../section/go";
import { Levels } from "../section/Levels";
import { levelFields, levelOf, thresholdsOf, turnedOff, type Level, type Thresholds } from "../section/levelWords";
import type { SectionPlan } from "../section/meet";
import { PLACES } from "../section/places";
import { DAY, HOUR, MINUTE, none, sayTime, some, toldOf, type Told } from "../section/say";
import { Beside, Section } from "../section/Section";
import { sayThings, Things } from "../section/Things";
import { ToldNow } from "../section/ToldNow";
import { nobodyRisk, useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";
import { OverNow, type LevelFacts } from "./over";
import { OwnLevelsForm, type SourceState } from "./OwnLevelsForm";
import { levelsOf, readOwn, sayOwn, SERVER_LEVELS, SOURCE_LEVELS, writeOwn, type OwnLevels, type ServerLevel, type SourceLevel, type SourceRules } from "./webhookLevels";

type Settings = Partial<Record<ServerLevel, Thresholds>> & { defaults?: SourceRules; sources?: Record<string, SourceRules>; drain_failing_minutes?: number; not_reporting_seconds?: number; recipients?: Recipients };

type Form = Told & Record<ServerLevel | SourceLevel, Level> & {
  sources: OwnLevels[];
  /** The three are in seconds. Null is off. */
  refusals: number | null;
  drain_failing_minutes: number | null;
  not_reporting_seconds: number | null;
  /** In minutes, for every source. The page has no field for it: a normal pause is different for each. */
  everyQuiet: number;
};

interface Facts extends LevelFacts {
  sources?: SourceState[];
  /** They have levels of their own and do not exist any more. */
  gone?: string[];
}

const ALL_LEVELS = [...SOURCE_LEVELS, ...SERVER_LEVELS];
const say = (n: number | null) => sayTime(n, "off");

const PLAN: SectionPlan<Settings, Form, Facts> = {
  id: "webhooks",
  path: "/settings/webhook-alert",
  fields: [
    { id: "sources", label: "Custom thresholds for a source", noUsual: true, say: (all: OwnLevels[]) => sayThings(all.map((o) => `${o.source}: ${sayOwn(o)}`)) },
    ...levelFields<Form>(SOURCE_LEVELS).map((f) => ({ ...f, from: "defaults" })),
    { id: "refusals", label: "Events lost", from: "defaults", say },
    ...levelFields<Form>(SERVER_LEVELS),
    { id: "drain_failing_minutes", label: "Event storage failing for", say },
    { id: "not_reporting_seconds", label: "Server not reporting for", say },
  ],
  read: (s) => ({
    ...toldOf(s),
    ...levelsOf(SOURCE_LEVELS, (id) => levelOf(s.defaults?.[id])),
    ...levelsOf(SERVER_LEVELS, (id) => levelOf(s[id])),
    sources: Object.entries(s.sources ?? {}).map(([name, rules]) => readOwn(name, rules)).sort((a, b) => compareNames(a.source, b.source)),
    refusals: some(s.defaults?.refusal_minutes, MINUTE),
    everyQuiet: s.defaults?.silent_after_minutes ?? 0,
    drain_failing_minutes: some(s.drain_failing_minutes, MINUTE),
    not_reporting_seconds: some(s.not_reporting_seconds),
  }),
  write: (f) => ({
    recipients: f.recipients,
    ...levelsOf(SERVER_LEVELS, (id) => thresholdsOf(f[id])),
    defaults: { ...levelsOf(SOURCE_LEVELS, (id) => thresholdsOf(f[id])), refusal_minutes: none(f.refusals, MINUTE), silent_after_minutes: f.everyQuiet },
    sources: Object.fromEntries(f.sources.map((o) => [o.source, writeOwn(o)])),
    drain_failing_minutes: none(f.drain_failing_minutes, MINUTE),
    not_reporting_seconds: none(f.not_reporting_seconds),
  }),
  risks: (was, now) => [
    ...nobodyRisk(was, now, "No alerts are sent when webhooks are delayed, rejected or lost."),
    ...turnedOff(ALL_LEVELS, (id) => was[id as ServerLevel], (id) => now[id as ServerLevel]),
  ],
};

type State = ReturnType<typeof useAlert<Settings, Form, Facts>>;

const ABOUT = "Leave a threshold empty to turn it off. A follow-up message is sent when the problem is resolved.";

export function Webhooks() {
  const s = useAlert(PLAN);
  return (
    <Section
      of={s}
      title="Webhooks"
      about="Alerts when incoming webhooks are delayed, rejected or lost."
      actions={<GoTo to={PLACES.webhooks} variant="outline">Open Webhooks</GoTo>}
      trouble={s.nobody && <><b>No recipients.</b> Problems are still shown under Webhooks.</>}
      side={
        <>
          <ToldNow {...s.toldNow} />
          <OverNow over={s.facts?.over} fine={s.facts?.sources?.length === 0 ? "There are no sources yet." : "None."} failed={s.factsFailed} />
          <Unwatched sources={s.facts?.sources} />
        </>
      }
    >
      {() => (
        <>
          <Sources s={s} />
          <ServerLevels s={s} />
          <WhoIsTold {...s.who()} kind="Alerts" more="Alerts never include the content of an event." />
        </>
      )}
    </Section>
  );
}

/** What is judged for each source. */
function Sources({ s }: { s: State }) {
  const { facts } = s;
  const form = s.form!;
  // The figures name a level of all sources by where it is kept.
  const now = Object.fromEntries(SOURCE_LEVELS.map((l) => [l.id, facts?.now?.[`defaults.${l.id}`]]));
  return (
    <>
      <SettingsGroup title="Alerts for individual sources">
        <Setting {...s.setting("sources")} wide>
          <Things
            {...s.on("sources")}
            was={s.was?.sources}
            idOf={(o) => o.source}
            row={(o) => ({ title: o.source, text: sayOwn(o), trouble: facts?.gone?.includes(o.source) && "This source no longer exists" })}
            add="Add source"
            none="All sources use the thresholds below. No alerts are sent when a source stops sending events."
            help="Add source here to get an alert when it stops sending events, or to use different thresholds for it."
            form={(p) => <OwnLevelsForm {...p} sources={facts?.sources} all={form} />}
          />
        </Setting>
      </SettingsGroup>
      <Levels
        title="Thresholds for all sources"
        about={`${ABOUT} Channels get the alert again after their repeat interval.`}
        specs={SOURCE_LEVELS}
        value={(id) => form[id as SourceLevel]}
        onChange={(id, level) => s.set({ [id]: level })}
        setting={(id) => s.setting(id as SourceLevel)}
        now={now}
      >
        <Setting {...s.setting("refusals")} wide>
          <DurationField {...s.on("refusals")} min={MINUTE} max={HOUR} units={["m"]} empty="Off" example="5 minutes" help="Events could not be stored because the buffer or the disk was full. One lost event in this period is a warning. One in every minute of it is critical. Leave empty to turn off." />
        </Setting>
      </Levels>
    </>
  );
}

function ServerLevels({ s }: { s: State }) {
  const form = s.form!;
  return (
    <Levels
      title="Thresholds for each webhook server"
      about="Events are held in a buffer on the server’s disk until they are saved to file storage. If the buffer fills up, new events are rejected."
      specs={SERVER_LEVELS}
      value={(id) => form[id as ServerLevel]}
      onChange={(id, level) => s.set({ [id]: level })}
      setting={(id) => s.setting(id as ServerLevel)}
      now={s.facts?.now}
    >
      <Setting {...s.setting("drain_failing_minutes")}>
        <DurationField {...s.on("drain_failing_minutes")} min={MINUTE} max={DAY} units={["m", "h"]} empty="Off" example="5 minutes" help="Critical after this time, regardless of the number of attempts. Leave empty to turn off." />
      </Setting>
      <Setting {...s.setting("not_reporting_seconds")}>
        <DurationField {...s.on("not_reporting_seconds")} min={1} max={DAY} units={["s", "m", "h"]} empty="Off" example="2 minutes" help="A server that has buffered events and does not report for this long is critical. Leave empty to turn off." />
      </Setting>
    </Levels>
  );
}

const FIRST = 5;

/** A sender that has stopped is only noticed where a time is set. */
function Unwatched({ sources }: { sources?: SourceState[] }) {
  if (!sources?.length) return null;
  const quiet = sources.filter((x) => !x.watched).map((x) => x.name);
  return (
    <Beside title="Sources without an inactivity alert">
      {quiet.length === 0 && <p>None. Every source has an inactivity alert.</p>}
      {quiet.length > 0 && <ul>{quiet.slice(0, FIRST).map((name) => <li key={name} className="border-t py-1.5 wrap-anywhere last:pb-0">{name}</li>)}</ul>}
      {quiet.length > FIRST && <p className="text-xs text-muted-foreground">and {quiet.length - FIRST} more</p>}
    </Beside>
  );
}
