import type { Recipients } from "@/api/admin/hooks/settingSections";
import { DurationField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { GoTo } from "../section/go";
import { Levels } from "../section/Levels";
import { levelFields, levelOf, thresholdsOf, turnedOff, type Level, type LevelSpec, type Thresholds } from "../section/levelWords";
import type { SectionPlan } from "../section/meet";
import { PLACES } from "../section/places";
import { DAY, none, sayTime, some, toldOf, type Told } from "../section/say";
import { Section } from "../section/Section";
import { ToldNow } from "../section/ToldNow";
import { nobodyRisk, useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";
import { OverNow, type LevelFacts } from "./over";

const LEVELS = [
  { id: "transaction_id_age", label: "Transactions since the last clean-up", short: "transactions since the last clean-up", help: "If this grows too large, the database stops accepting changes. PostgreSQL’s own clean-up keeps it low.", unit: "transactions", max: 2_000_000_000, equal: true },
  { id: "idle_in_transaction_seconds", label: "Transaction left open", short: "transaction left open", help: "A program started a change and never finished it. That blocks other programs.", unit: "seconds", max: 86_400, equal: true },
  { id: "connections_percent", label: "Connections in use", short: "connections", help: "When all are in use, nobody can connect any more.", unit: "% of the most allowed", max: 100, equal: true },
  { id: "invalid_indexes", label: "Broken indexes", short: "broken indexes", help: "An index that could not be built. It costs time and does not make anything faster.", unit: "indexes", max: 10_000, equal: true },
  { id: "dead_tuple_percent", label: "Deleted rows that still use space", short: "deleted rows", help: "In tables with 1,000 rows or more. Many of them make queries slow.", unit: "% of a table", max: 100, equal: true },
  { id: "drift_objects", label: "Differences from the migrations", short: "differences", help: "Tables, indexes or other parts that are not as the migrations build them.", unit: "parts", max: 10_000, equal: true },
] as const satisfies readonly LevelSpec[];

type LevelId = (typeof LEVELS)[number]["id"];

type Settings = Partial<Record<LevelId, Thresholds>> & { interval_seconds?: number; history_days?: number; long_running_seconds?: number; recipients?: Recipients };

type Form = Told & Record<LevelId, Level> & {
  interval_seconds: number | null;
  /** In seconds. */
  history_days: number | null;
  long_running_seconds: number | null;
};

const levels = <V,>(of: (id: LevelId) => V) => Object.fromEntries(LEVELS.map((l) => [l.id, of(l.id)])) as Record<LevelId, V>;
const say = (n: number | null) => sayTime(n);

const PLAN: SectionPlan<Settings, Form, LevelFacts> = {
  id: "application-databases",
  path: "/appdb-health/settings",
  fields: [
    { id: "interval_seconds", label: "Check every", say },
    { id: "history_days", label: "Keep the measurements for", say },
    { id: "long_running_seconds", label: "A query is long-running after", say },
    ...levelFields<Form>(LEVELS),
  ],
  read: (s) => ({ ...toldOf(s), ...levels((id) => levelOf(s[id])), interval_seconds: some(s.interval_seconds), history_days: some(s.history_days, DAY), long_running_seconds: some(s.long_running_seconds) }),
  write: (f) => ({ ...f, ...levels((id) => thresholdsOf(f[id])), interval_seconds: none(f.interval_seconds), history_days: none(f.history_days, DAY), long_running_seconds: none(f.long_running_seconds) }),
  risks: (was, now) => [...nobodyRisk(was, now, "Nobody is told when something is wrong with a database. The health page still shows it."), ...turnedOff(LEVELS, (id) => was[id as LevelId], (id) => now[id as LevelId])],
};

export function AppDatabases() {
  const s = useAlert(PLAN);
  return (
    <Section
      of={s}
      title="Application databases"
      about="How often the databases of applications are checked, and when people are told that something is wrong."
      actions={<GoTo to={PLACES.applicationDatabases} variant="outline">Open the databases</GoTo>}
      trouble={s.nobody && <><b>Nobody is told.</b> The health page still shows what is wrong.</>}
      side={<><ToldNow {...s.toldNow} /><OverNow over={s.facts?.over} fine="None. All databases are well." failed={s.factsFailed} /></>}
    >
      {(form) => (
        <>
          <SettingsGroup title="Checking">
            <Setting {...s.setting("interval_seconds")}>
              <DurationField {...s.on("interval_seconds")} required min={10} max={DAY} units={["s", "m", "h"]} example="5 minutes" />
            </Setting>
            <Setting {...s.setting("history_days")}>
              <DurationField {...s.on("history_days")} required min={DAY} max={3650 * DAY} units={["d"]} example="30 days" help="The charts of a database go back this far." />
            </Setting>
            <Setting {...s.setting("long_running_seconds")}>
              <DurationField {...s.on("long_running_seconds")} required min={1} max={DAY} units={["s", "m", "h"]} example="1 minute" help="It is then listed on the health page. Nobody is told." />
            </Setting>
          </SettingsGroup>
          <Levels
            title="When to tell people"
            about="Leave a level empty to turn it off. People are told again when it is over."
            specs={LEVELS}
            value={(id) => form[id as LevelId]}
            onChange={(id, level) => s.set({ [id]: level })}
            setting={(id) => s.setting(id as LevelId)}
            now={s.facts?.now}
          />
          <WhoIsTold {...s.who()} kind="Alerts" />
        </>
      )}
    </Section>
  );
}
