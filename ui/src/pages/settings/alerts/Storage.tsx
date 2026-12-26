import { useStorageReport } from "@/api/admin/hooks/storage";
import type { Recipients } from "@/api/admin/hooks/settingSections";
import { DurationField, SizeField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { formatBytes } from "@/lib/format";
import type { Risk } from "@/lib/settings";
import { compareNames } from "@/lib/sortByName";
import { GoTo } from "../section/go";
import { Levels } from "../section/Levels";
import { levelFields, levelOf, thresholdsOf, turnedOff, type Level, type LevelSpec, type Thresholds } from "../section/levelWords";
import type { SectionPlan } from "../section/meet";
import { PLACES } from "../section/places";
import { DAY, none, sayTime, some, toldOf, type Told } from "../section/say";
import { Section } from "../section/Section";
import { sayThings, Things } from "../section/Things";
import { ToldNow } from "../section/ToldNow";
import { nobodyRisk, useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";
import { BudgetForm, MAX_BYTES, type Budget } from "./BudgetForm";
import { Disks, type Cluster } from "./Disks";
import { OverNow, type LevelFacts } from "./over";

const LEVELS = [
  { id: "used_percent", label: "Room that is used", short: "room that is used", help: "Of the database, of each bucket with a budget and of each disk.", unit: "%", max: 100 },
  { id: "days_left", label: "Days until it is full", short: "days until it is full", help: "Counted from how fast it grew over the last 7 and 30 days.", unit: "days", max: 3650, low: true },
] as const satisfies readonly LevelSpec[];

interface Settings {
  database_limit_bytes?: number;
  budgets?: Record<string, number>;
  seaweedfs?: Partial<Cluster>;
  history_days?: number;
  used_percent?: Thresholds;
  days_left?: Thresholds;
  recipients?: Recipients;
}

interface Form extends Told {
  database_limit_bytes: number | null;
  budgets: Budget[];
  master_url: string;
  volume_urls: string[];
  /** In seconds. */
  history_days: number | null;
  used_percent: Level;
  days_left: Level;
}

interface Facts extends LevelFacts {
  /** The limits that were set when the platform was installed. */
  installed?: Record<string, number>;
}

const GROWTH_NEEDS = 15;

function shorter(was: Form, now: Form): Risk[] {
  if (now.history_days === null || was.history_days === null || now.history_days >= was.history_days) return [];
  const days = now.history_days / DAY;
  const text = `Measurements older than ${sayTime(now.history_days)} are deleted. They cannot be brought back.${days < GROWTH_NEEDS ? " The growth over 30 days is not shown any more." : ""}`;
  return [{ title: "Keep the measurements for a shorter time?", text, act: "Save it" }];
}

const PLAN: SectionPlan<Settings, Form, Facts> = {
  id: "storage",
  path: "/settings/storage",
  fields: [
    { id: "database_limit_bytes", label: "The database may grow to", say: (n: number | null) => (n === null ? "not known" : formatBytes(n)) },
    { id: "budgets", label: "Budgets for buckets", say: (all: Budget[]) => sayThings(all.map((b) => `${b.bucket}: ${formatBytes(b.bytes)}`)) },
    { id: "master_url", label: "Address of the SeaweedFS master", from: "seaweedfs" },
    { id: "volume_urls", label: "Addresses of the volume servers", from: "seaweedfs", say: (all: string[]) => sayThings(all) },
    { id: "history_days", label: "Keep the measurements for", say: (n: number | null) => sayTime(n) },
    ...levelFields<Form>(LEVELS),
  ],
  read: (s) => ({
    ...toldOf(s),
    database_limit_bytes: some(s.database_limit_bytes),
    budgets: Object.entries(s.budgets ?? {}).map(([bucket, bytes]) => ({ bucket, bytes })).sort((a, b) => compareNames(a.bucket, b.bucket)),
    master_url: s.seaweedfs?.master_url ?? "",
    volume_urls: s.seaweedfs?.volume_urls ?? [],
    history_days: some(s.history_days, DAY),
    used_percent: levelOf(s.used_percent),
    days_left: levelOf(s.days_left),
  }),
  write: ({ master_url, volume_urls, budgets, ...f }) => ({
    recipients: f.recipients,
    database_limit_bytes: none(f.database_limit_bytes),
    budgets: Object.fromEntries(budgets.map((b) => [b.bucket, b.bytes])),
    seaweedfs: { master_url: master_url.trim(), volume_urls },
    history_days: none(f.history_days, DAY),
    used_percent: thresholdsOf(f.used_percent),
    days_left: thresholdsOf(f.days_left),
  }),
  risks: (was, now) => [
    ...nobodyRisk(was, now, "Nobody is told when something fills up. The page Storage still shows it."),
    ...shorter(was, now),
    ...turnedOff(LEVELS, (id) => was[id as "days_left"], (id) => now[id as "days_left"]),
  ],
};

export function Storage() {
  const s = useAlert(PLAN);
  const { data: report } = useStorageReport();
  const cluster = Boolean(report?.seaweedfs_buckets.length || s.was?.master_url || s.form?.master_url);
  const rowOf = ({ bucket, bytes }: Budget) => {
    const used = report?.buckets.find((b) => b.bucket === bucket);
    const installed = s.facts?.installed?.[bucket];
    const text = `Up to ${formatBytes(bytes)}${used ? `, ${formatBytes(used.bytes)} now` : ""}${installed ? `. Set to ${formatBytes(installed)} when the platform was installed` : ""}`;
    return { title: bucket, text, trouble: report && !used && "This bucket does not exist any more" };
  };
  return (
    <Section
      of={s}
      title="Storage"
      about="How much room there is where the portal cannot find it out, and when people are told that something fills up."
      actions={<GoTo to={PLACES.storage} variant="outline">Open Storage</GoTo>}
      trouble={s.nobody && <><b>Nobody is told.</b> The page Storage still shows what fills up.</>}
      side={<><ToldNow {...s.toldNow} /><OverNow over={s.facts?.over} fine="Nothing." failed={s.factsFailed} /></>}
    >
      {(form) => (
        <>
          <SettingsGroup title="How much room there is">
            <Setting {...s.setting("database_limit_bytes")} now={report && `It has ${formatBytes(report.database.bytes)} now.`}>
              <SizeField {...s.on("database_limit_bytes")} min={1024 ** 2} max={MAX_BYTES} units={["MB", "GB", "TB"]} empty="Not known" example="50 GB" help="The size of its disk, or what your provider allows. Leave it empty if you do not know. Then nobody is told when it fills up." />
            </Setting>
            <Setting {...s.setting("budgets")} wide>
              <Things
                {...s.on("budgets")}
                was={s.was?.budgets}
                idOf={(b) => b.bucket}
                row={rowOf}
                add="Add a budget"
                none="No bucket has a budget."
                help="For a bucket whose free space the portal cannot read. A budget here replaces one that was set when the platform was installed."
                form={(p) => <BudgetForm {...p} buckets={report?.buckets} />}
              />
            </Setting>
          </SettingsGroup>
          {cluster && <Disks master={s.on("master_url")} volumes={s.on("volume_urls")} setting={s.setting} />}
          <SettingsGroup title="Measurements">
            <Setting {...s.setting("history_days")}>
              <DurationField {...s.on("history_days")} required min={DAY} max={3650 * DAY} units={["d"]} example="180 days" help={`The charts go back this far. The growth over 30 days needs at least ${GROWTH_NEEDS}.`} />
            </Setting>
          </SettingsGroup>
          <Levels
            title="When to tell people"
            about="Leave a level empty to turn it off. People are told again when it is over. Channels also get the alert again after their repeat time."
            specs={LEVELS}
            value={(id) => form[id as "days_left"]}
            onChange={(id, level) => s.set({ [id]: level })}
            setting={(id) => s.setting(id as "days_left")}
            now={s.facts?.now}
          />
          <WhoIsTold {...s.who()} kind="Alerts" />
        </>
      )}
    </Section>
  );
}
