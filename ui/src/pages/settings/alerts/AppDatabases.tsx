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
  { id: "transaction_id_age", label: "Transactions since the last vacuum", short: "transactions since the last vacuum", help: "If this number gets too high, PostgreSQL stops accepting changes. Autovacuum normally keeps it low.", unit: "transactions", max: 2_000_000_000, equal: true },
  { id: "idle_in_transaction_seconds", label: "Oldest open transaction", short: "oldest open transaction", help: "A transaction that is never finished blocks other programs.", unit: "seconds", max: 86_400, equal: true },
  { id: "connections_percent", label: "Connections in use", short: "connections", help: "When the limit is reached, no new connections are possible.", unit: "% of the maximum", max: 100, equal: true },
  { id: "invalid_indexes", label: "Invalid indexes", short: "invalid indexes", help: "Indexes that failed to build. They slow down writes and are not used by queries.", unit: "indexes", max: 10_000, equal: true },
  { id: "dead_tuple_percent", label: "Space used by deleted rows", short: "deleted rows", help: "For tables with 1,000 rows or more and at least 10 MB of deleted rows that autovacuum has not removed for several minutes. A high share slows down queries.", unit: "% of a table", max: 100, equal: true },
  { id: "drift_objects", label: "Differences from the migrations", short: "differences", help: "Tables, indexes and other objects that do not match the migrations.", unit: "parts", max: 10_000, equal: true },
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
    { id: "history_days", label: "Keep history for", say },
    { id: "long_running_seconds", label: "Report a query as long-running after", say },
    ...levelFields<Form>(LEVELS),
  ],
  read: (s) => ({ ...toldOf(s), ...levels((id) => levelOf(s[id])), interval_seconds: some(s.interval_seconds), history_days: some(s.history_days, DAY), long_running_seconds: some(s.long_running_seconds) }),
  write: (f) => ({ ...f, ...levels((id) => thresholdsOf(f[id])), interval_seconds: none(f.interval_seconds), history_days: none(f.history_days, DAY), long_running_seconds: none(f.long_running_seconds) }),
  risks: (was, now) => [...nobodyRisk(was, now, "No alerts are sent about database problems. They are still shown on the health page."), ...turnedOff(LEVELS, (id) => was[id as LevelId], (id) => now[id as LevelId])],
};

export function AppDatabases() {
  const s = useAlert(PLAN);
  return (
    <Section
      of={s}
      title="Application databases"
      about="Health checks and alerts for the databases of applications."
      actions={<GoTo to={PLACES.applicationDatabases} variant="outline">Open databases</GoTo>}
      trouble={s.nobody && <><b>No recipients.</b> Problems are still shown on the health page.</>}
      side={<><ToldNow {...s.toldNow} /><OverNow over={s.facts?.over} fine="None. All databases are healthy." failed={s.factsFailed} /></>}
    >
      {(form) => (
        <>
          <SettingsGroup title="Health checks">
            <Setting {...s.setting("interval_seconds")}>
              <DurationField {...s.on("interval_seconds")} required min={10} max={DAY} units={["s", "m", "h"]} example="5 minutes" />
            </Setting>
            <Setting {...s.setting("history_days")}>
              <DurationField {...s.on("history_days")} required min={DAY} max={3650 * DAY} units={["d"]} example="30 days" help="How far back the charts go." />
            </Setting>
            <Setting {...s.setting("long_running_seconds")}>
              <DurationField {...s.on("long_running_seconds")} required min={1} max={DAY} units={["s", "m", "h"]} example="1 minute" help="Listed on the health page. No alert is sent." />
            </Setting>
          </SettingsGroup>
          <Levels
            title="Alert thresholds"
            about="Leave a threshold empty to turn it off. A follow-up message is sent when the problem is resolved."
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
