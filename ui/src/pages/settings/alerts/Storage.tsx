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
  { id: "used_percent", label: "Space used", short: "space used", help: "Applies to the database, each bucket with a size limit, and each disk.", unit: "%", max: 100 },
  { id: "days_left", label: "Days until full", short: "days until full", help: "Estimated from the growth over the last 7 and 30 days.", unit: "days", max: 3650, low: true },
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
  const text = `History older than ${sayTime(now.history_days)} is deleted. This cannot be undone.${days < GROWTH_NEEDS ? " Growth over 30 days is no longer shown." : ""}`;
  return [{ title: "Keep history for a shorter time?", text, act: "Save" }];
}

const PLAN: SectionPlan<Settings, Form, Facts> = {
  id: "storage",
  path: "/settings/storage",
  fields: [
    { id: "database_limit_bytes", label: "Database size limit", say: (n: number | null) => (n === null ? "unknown" : formatBytes(n)) },
    { id: "budgets", label: "Bucket size limits", say: (all: Budget[]) => sayThings(all.map((b) => `${b.bucket}: ${formatBytes(b.bytes)}`)) },
    { id: "master_url", label: "SeaweedFS master address", from: "seaweedfs" },
    { id: "volume_urls", label: "SeaweedFS volume server addresses", from: "seaweedfs", say: (all: string[]) => sayThings(all) },
    { id: "history_days", label: "Keep history for", say: (n: number | null) => sayTime(n) },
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
    ...nobodyRisk(was, now, "No alerts are sent when storage fills up. Storage use is still shown on the Storage page."),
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
    const text = `Up to ${formatBytes(bytes)}${used ? `, ${formatBytes(used.bytes)} used` : ""}${installed ? `. Configured limit: ${formatBytes(installed)}` : ""}`;
    return { title: bucket, text, trouble: report && !used && "This bucket no longer exists" };
  };
  return (
    <Section
      of={s}
      title="Storage"
      about="Size limits, and alerts when storage fills up."
      actions={<GoTo to={PLACES.storage} variant="outline">Open Storage</GoTo>}
      trouble={s.nobody && <><b>No recipients.</b> Storage use is still shown on the Storage page.</>}
      side={<><ToldNow {...s.toldNow} /><OverNow over={s.facts?.over} fine="None." failed={s.factsFailed} /></>}
    >
      {(form) => (
        <>
          <SettingsGroup title="Size limits">
            <Setting {...s.setting("database_limit_bytes")} now={report && `${formatBytes(report.database.bytes)} used now.`}>
              <SizeField {...s.on("database_limit_bytes")} min={1024 ** 2} max={MAX_BYTES} units={["MB", "GB", "TB"]} empty="Not set" example="50 GB" help="The size of the disk, or the limit set by your provider. If this is empty, no alerts are sent for the database." />
            </Setting>
            <Setting {...s.setting("budgets")} wide>
              <Things
                {...s.on("budgets")}
                was={s.was?.budgets}
                idOf={(b) => b.bucket}
                row={rowOf}
                add="Add size limit"
                none="No buckets have a size limit."
                help="For buckets whose free space cannot be read. A limit set here replaces the one in the configuration file."
                form={(p) => <BudgetForm {...p} buckets={report?.buckets} />}
              />
            </Setting>
          </SettingsGroup>
          {cluster && <Disks master={s.on("master_url")} volumes={s.on("volume_urls")} setting={s.setting} />}
          <SettingsGroup title="History">
            <Setting {...s.setting("history_days")}>
              <DurationField {...s.on("history_days")} required min={DAY} max={3650 * DAY} units={["d"]} example="180 days" help={`How far back the charts go. The 30-day growth needs at least ${GROWTH_NEEDS} days.`} />
            </Setting>
          </SettingsGroup>
          <Levels
            title="Alert thresholds"
            about="Leave a threshold empty to turn it off. A follow-up message is sent when the problem is resolved. Channels get the alert again after their repeat interval."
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
