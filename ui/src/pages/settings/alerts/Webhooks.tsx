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
    { id: "sources", label: "Sources with their own levels", noUsual: true, say: (all: OwnLevels[]) => sayThings(all.map((o) => `${o.source}: ${sayOwn(o)}`)) },
    ...levelFields<Form>(SOURCE_LEVELS).map((f) => ({ ...f, from: "defaults" })),
    { id: "refusals", label: "Events that could not be stored", from: "defaults", say },
    ...levelFields<Form>(SERVER_LEVELS),
    { id: "drain_failing_minutes", label: "Moving events fails for", say },
    { id: "not_reporting_seconds", label: "A server with waiting events does not report for", say },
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
    ...nobodyRisk(was, now, "Nobody is told when webhooks are late, refused or lost."),
    ...turnedOff(ALL_LEVELS, (id) => was[id as ServerLevel], (id) => now[id as ServerLevel]),
  ],
};

type State = ReturnType<typeof useAlert<Settings, Form, Facts>>;

const ABOUT = "Leave a level empty to turn it off. People are told again when it is over.";

export function Webhooks() {
  const s = useAlert(PLAN);
  return (
    <Section
      of={s}
      title="Webhooks"
      about="When people are told that incoming webhooks arrive late, are refused or could be lost."
      actions={<GoTo to={PLACES.webhooks} variant="outline">Open Webhooks</GoTo>}
      trouble={s.nobody && <><b>Nobody is told.</b> Webhooks still shows what is wrong.</>}
      side={
        <>
          <ToldNow {...s.toldNow} />
          <OverNow over={s.facts?.over} fine={s.facts?.sources?.length === 0 ? "There are no sources yet." : "Nothing."} failed={s.factsFailed} />
          <Unwatched sources={s.facts?.sources} />
        </>
      }
    >
      {() => (
        <>
          <Sources s={s} />
          <ServerLevels s={s} />
          <WhoIsTold {...s.who()} kind="Alerts" more="No alert holds the content of an event." />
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
      <SettingsGroup title="When a source goes quiet, or needs its own levels">
        <Setting {...s.setting("sources")} wide>
          <Things
            {...s.on("sources")}
            was={s.was?.sources}
            idOf={(o) => o.source}
            row={(o) => ({ title: o.source, text: sayOwn(o), trouble: facts?.gone?.includes(o.source) && "This source does not exist any more" })}
            add="Add a source"
            none="All sources have the levels below. Nobody is told when a source goes quiet."
            help="Nobody is told that a source has gone quiet unless it is listed here with a time."
            form={(p) => <OwnLevelsForm {...p} sources={facts?.sources} all={form} />}
          />
        </Setting>
      </SettingsGroup>
      <Levels
        title="Levels for every source"
        about={`${ABOUT} Channels also get the alert again after their repeat time.`}
        specs={SOURCE_LEVELS}
        value={(id) => form[id as SourceLevel]}
        onChange={(id, level) => s.set({ [id]: level })}
        setting={(id) => s.setting(id as SourceLevel)}
        now={now}
      >
        <Setting {...s.setting("refusals")} wide>
          <DurationField {...s.on("refusals")} min={MINUTE} max={HOUR} units={["m"]} empty="Off" example="5 minutes" help="The buffer or the disk was full. One in this time is a warning. One in every minute of it is critical. Leave it empty to turn it off." />
        </Setting>
      </Levels>
    </>
  );
}

function ServerLevels({ s }: { s: State }) {
  const form = s.form!;
  return (
    <Levels
      title="Levels for each server that receives webhooks"
      about="Events wait in a buffer on the disk of the server until they are in the file storage. If that takes too long, new events are refused."
      specs={SERVER_LEVELS}
      value={(id) => form[id as ServerLevel]}
      onChange={(id, level) => s.set({ [id]: level })}
      setting={(id) => s.setting(id as ServerLevel)}
      now={s.facts?.now}
    >
      <Setting {...s.setting("drain_failing_minutes")}>
        <DurationField {...s.on("drain_failing_minutes")} min={MINUTE} max={DAY} units={["m", "h"]} empty="Off" example="5 minutes" help="Critical after this time, however often it was tried. Leave it empty to turn it off." />
      </Setting>
      <Setting {...s.setting("not_reporting_seconds")}>
        <DurationField {...s.on("not_reporting_seconds")} min={1} max={DAY} units={["s", "m", "h"]} empty="Off" example="2 minutes" help="Critical after this time. Leave it empty to turn it off." />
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
    <Beside title="Nobody is told when these go quiet">
      {quiet.length === 0 && <p>None. Every source has a time.</p>}
      {quiet.length > 0 && <ul>{quiet.slice(0, FIRST).map((name) => <li key={name} className="border-t py-1.5 wrap-anywhere last:pb-0">{name}</li>)}</ul>}
      {quiet.length > FIRST && <p className="text-xs text-muted-foreground">and {quiet.length - FIRST} more</p>}
    </Beside>
  );
}
