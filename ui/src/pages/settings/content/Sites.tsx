import { useKeepPreview } from "@/api/admin/hooks/siteChecks";
import { SwitchField, RadioField } from "@/components/ui/choice-field";
import { DurationField, NumberField, SizeField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { useDebounced } from "@/lib/useDebounced";
import { plural, sayCount } from "@/lib/values";
import { GoTo } from "../section/go";
import { PLACES } from "../section/places";
import { DAY, HOUR } from "../section/say";
import { Section } from "../section/Section";
import { Texts } from "../section/Texts";
import { useSection, type SectionOf } from "../section/useSection";
import { addressesIn, rangeProblem } from "./hosts";
import { Instructions } from "./Instructions";
import { PagesDomain, PointsTo, PointsToName } from "./PagesDomain";
import { CLEANUP, deletesMore, SITES_PLAN, sitesRisks, type SitesFacts, type SitesForm } from "./sitesPlan";

const MB = 1024 ** 2;
const TB = 1024 ** 4;
const PAUSE_MS = 400;

type State = SectionOf<object, SitesForm, SitesFacts>;

export function Sites() {
  const s = useSection(SITES_PLAN);
  const { was, facts } = s;
  const trouble = s.view?.attention;
  const less = was && s.form ? deletesMore(was, s.form) : null;
  const preview = useKeepPreview(useDebounced(less, PAUSE_MS));
  const risks = was && s.form && s.dirty ? sitesRisks(was, s.form, facts, less === null ? undefined : preview.data) : undefined;
  return (
    <Section
      of={{ ...s, section: { ...s.section, risks } }}
      title="Sites"
      about="Addresses and limits of the sites and application pages that people build here."
      actions={<GoTo to={PLACES.sites} variant="outline">Open Sites</GoTo>}
      trouble={trouble && <><b>{trouble}.</b> It runs again within a day. Until then, older releases take up room.</>}
    >
      {(form) => (
        <>
          <SettingsGroup title="Addresses">
            <Setting {...s.setting("pages_domain")} wide><PagesDomain {...s.on("pages_domain")} /></Setting>
            <Setting {...s.setting("domain_target")} wide><PointsToName {...s.on("domain_target")} /></Setting>
            <Setting {...s.setting("domain_addresses")} wide><PointsTo {...s.on("domain_addresses")} domain={form.pages_domain} /></Setting>
            <Setting {...s.setting("dns_instructions")} says={form.dns_instructions || "None"} wide><Instructions {...s.on("dns_instructions")} addresses={form.domain_addresses} /></Setting>
          </SettingsGroup>
          <Limits s={s} form={form} />
          <Releases s={s} form={form} />
          <Traffic s={s} on={form.traffic_enabled} />
          <SettingsGroup title="Sign-in of applications">
            <Setting {...s.setting("identity_private_cidrs")} wide>
              <Texts
                {...s.on("identity_private_cidrs")}
                one="range"
                max={50}
                placeholder="10.20.0.0/16"
                check={rangeProblem}
                help="Only needed if an application signs people in through a server inside your own network. Type the range where that server is. All other private addresses are refused."
              />
              <Ranges ranges={form.identity_private_cidrs} />
            </Setting>
          </SettingsGroup>
        </>
      )}
    </Section>
  );
}

/** How large each range is: a range that is too wide opens more than the one server. */
function Ranges({ ranges }: { ranges: string[] }) {
  const known = ranges.filter((r) => !rangeProblem(r));
  if (known.length === 0) return null;
  return (
    <ul aria-label="How many addresses each range has" className="grid gap-0.5 text-xs">
      {known.slice(0, 8).map((r) => {
        const n = addressesIn(r);
        return <li key={r} className="wrap-anywhere"><b>{r}</b> <span className="text-muted-foreground">{n === null ? "a very large number of addresses" : plural(n, "address", "addresses")}</span></li>;
      })}
      {known.length > 8 && <li className="text-muted-foreground">and {known.length - 8} more</li>}
    </ul>
  );
}

function Limits({ s, form }: { s: State; form: SitesForm }) {
  const { facts } = s;
  const some = Boolean(facts?.sites);
  return (
    <SettingsGroup title="Limits" about={some && "Sites that are over a new limit go on working. The limit counts for the next release."}>
      <Setting {...s.setting("max_release_files")} now={some ? `The largest has ${sayCount(facts!.largest_files)}.` : undefined}>
        <NumberField {...s.on("max_release_files")} required min={1} max={1_000_000} example="20,000" />
      </Setting>
      <Setting {...s.setting("max_file_bytes")}>
        <SizeField {...s.on("max_file_bytes")} required min={MB} max={TB} units={["MB", "GB"]} example="64 MB" />
      </Setting>
      <Setting {...s.setting("max_release_bytes")} now={some ? `The largest is ${formatBytes(facts!.largest_bytes)}.` : undefined}>
        <SizeField {...s.on("max_release_bytes")} required min={MB} max={10 * TB} units={["MB", "GB", "TB"]} example="2 GB" also={(n) => (n < (form.max_file_bytes ?? 0) ? "A release has to be at least as large as its largest file." : "")} />
      </Setting>
      <Setting {...s.setting("crawl_max_pages")}>
        <NumberField {...s.on("crawl_max_pages")} required min={1} max={100_000} example="2,000" help="The copy stops there, and says so." />
      </Setting>
    </SettingsGroup>
  );
}

function Releases({ s, form }: { s: State; form: SitesForm }) {
  return (
    <SettingsGroup title="Older releases">
      <Setting {...s.setting("all")} wide>
        <RadioField
          beside
          label="Keep"
          value={form.all ? "all" : "newest"}
          onChange={(v) => s.set({ all: v === "all" })}
          options={[
            { value: "newest", label: "The newest ones", help: "Of each site and each of its environments. Its owner can set another number." },
            { value: "all", label: "All of them", help: "The storage grows with each release." },
          ]}
          under={{ newest: <Setting {...s.setting("releases_keep")}><NumberField {...s.on("releases_keep")} required min={1} max={100_000} example="50" /></Setting> }}
        />
      </Setting>
      {!form.all && (
        <Setting {...s.setting("releases_mode")} wide>
          <RadioField beside {...s.on("releases_mode")} options={[{ value: "delete", ...CLEANUP.delete }, { value: "report", ...CLEANUP.report }]} />
        </Setting>
      )}
      <div className="col-span-full grid gap-0.5"><span className="font-semibold">Last cleanup</span><LastCleanup facts={s.facts} failed={s.factsFailed} /></div>
    </SettingsGroup>
  );
}

function LastCleanup({ facts, failed }: { facts?: SitesFacts; failed: boolean }) {
  const last = facts?.last_cleanup;
  if (failed) return <span>This could not be read. The settings work all the same.</span>;
  if (!last) return <span>No cleanup has run yet. The first runs within a day.</span>;
  const what = `${plural(last.releases, "release")} with ${formatBytes(last.bytes)}`;
  return (
    <span>
      <When at={last.at} />. {last.mode === "report" ? `It would have deleted ${what}. Nothing was deleted.` : `${what} ${last.releases === 1 ? "was" : "were"} deleted.`}
    </span>
  );
}

function Traffic({ s, on }: { s: State; on: boolean }) {
  return (
    <SettingsGroup title="Traffic">
      <Setting {...s.setting("traffic_enabled")} wide>
        <SwitchField {...s.on("traffic_enabled")} help="Each site shows how many requests it got, and how fast it answered. Nothing that a visitor sends is kept." />
      </Setting>
      {on && (
        <>
          <Setting {...s.setting("traffic_minute_hours")}>
            <DurationField {...s.on("traffic_minute_hours")} required min={HOUR} max={30 * DAY} units={["h", "d"]} example="24 hours" help="For the charts of the last hour and the last 24 hours." />
          </Setting>
          <Setting {...s.setting("traffic_hour_days")}>
            <DurationField {...s.on("traffic_hour_days")} required min={DAY} max={3650 * DAY} units={["d"]} example="90 days" help="For the charts of longer times." />
          </Setting>
        </>
      )}
    </SettingsGroup>
  );
}
