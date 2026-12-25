import { ChartColumn, Lock, Upload } from "lucide-react";

import { useTraffic, type TrafficFigures, type TrafficTotals } from "@/api/sites/traffic";
import { environmentOf, mayChange, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { ChartFrame } from "@/components/ui/chart";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { FigureCard, Figures } from "@/components/ui/figure";
import { NotLoaded, Note, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { formatShare, formatTook } from "@/lib/chart";
import { sayRange, type TimeRange } from "@/lib/chartTime";
import { homeZone, wallTime } from "@/lib/fieldTime";
import { sayCount, sayWhen } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { useSiteDialog, type SitePageProps } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { PageLink } from "../parts";
import { toRelease, wordsOf, type Navigate } from "../words";
import { OFFERED, readTraffic, writeTraffic } from "./address";
import { TrafficNumbers } from "./TrafficNumbers";
import { EnvironmentTraffic } from "./EnvironmentTraffic";

const ALL = "all";
const KEPT_DAYS = 90;

/** How much a site is asked for, how fast it answers, and whether answers fail (#3395). */
export function TrafficPage(props: SitePageProps) {
  const { site } = props;
  const ask = useSiteDialog();
  if (site.environments.length === 0) return <Say icon={Lock} title="No environment is shared with you">Ask <PersonName email={site.owner_email} /> to share an environment with you.</Say>;
  if (!site.environments.some((e) => e.release > 0)) {
    const publish = mayChange(site) && <Button type="button" onClick={() => ask({ kind: "publish" })}><Upload aria-hidden />Publish files…</Button>;
    return <Say icon={ChartColumn} title="There is no traffic yet" actions={publish || undefined}>The numbers start when the first release is online.</Say>;
  }
  return <Traffic {...props} />;
}

function NotRecorded({ onNavigate }: { onNavigate: Navigate }) {
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  if (!admin) return <Say icon={ChartColumn} title="Traffic is not recorded">An administrator turned off the recording of traffic for all sites.</Say>;
  return <Say icon={ChartColumn} title="Traffic is not recorded" actions={<Button type="button" onClick={() => onNavigate("/admin/settings/sites")}>Open the settings for sites</Button>}>The recording of traffic is turned off for all sites of this portal.</Say>;
}

function Traffic({ site, location, onNavigate }: SitePageProps) {
  const asked = readTraffic(location);
  const environment = environmentOf(site, asked.environment)?.name ?? "";
  const read = useTraffic(site.name, asked.range, environment);
  const go = (next: { range?: TimeRange; environment?: string }) => onNavigate(writeTraffic(location, { range: asked.range, environment, ...next }), { replace: true });
  const { data } = read;
  if (data && !data.recording) return <NotRecorded onNavigate={onNavigate} />;
  return (
    <>
      <p className="text-muted-foreground">Each page, picture and file that a browser loads is one request. Visitors are not counted, and neither are the pages they open.</p>
      <div className="flex flex-wrap items-start gap-2">
        <TimeRangeControl ranges={OFFERED} value={asked.range} onChange={(range) => go({ range })} keeps={data?.kept_days ?? KEPT_DAYS} compared={whyNotCompared(data)} />
        {site.environments.length > 1 && (
          <Select value={environment || ALL} onValueChange={(v) => go({ environment: v === ALL ? "" : v })}>
            <SelectTrigger aria-label="Environment" className="min-w-40 max-md:w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All environments</SelectItem>
              {site.environments.map((e) => <SelectItem key={e.name} value={e.name}>{e.name}</SelectItem>)}
            </SelectContent>
          </Select>
        )}
      </div>
      <Answer site={site} data={data} error={read.isError ? read.error : null} period={sayRange(asked.range, wallTime(new Date(), homeZone()).slice(0, 10))} environment={environment} onRetry={() => void read.refetch()} onNavigate={onNavigate} />
    </>
  );
}

const WHY = {
  not_kept: (kept: number) => `Not compared. The numbers go back ${kept} days`,
  not_measured: () => "Not compared. The time before was not recorded",
  too_new: () => "Not compared. The site is newer than that",
};
const whyNotCompared = (data?: TrafficFigures) => (data?.not_compared ? WHY[data.not_compared](data.kept_days) : undefined);

function Answer({ site, data, error, period, environment, onRetry, onNavigate }: { site: Site; data?: TrafficFigures; error: Error | null; period: string; environment: string; onRetry: () => void; onNavigate: Navigate }) {
  if (!data) return error ? <NotLoaded what="The numbers" still={wordsOf(error)} onRetry={onRetry} /> : <Coming />;
  return (
    <>
      {error && <Note tone="warn" title="The numbers could not be read again.">{wordsOf(error)} <Button type="button" variant="link" className="px-1" onClick={onRetry}>Try again</Button></Note>}
      <Failing site={site} data={data} onNavigate={onNavigate} />
      <Slow total={data.total} before={data.before} />
      <TrafficNumbers data={data} period={period} />
      {!environment && site.environments.length > 1 && <EnvironmentTraffic site={site} of={data.environments} />}
      <p className="text-muted-foreground">Requests to an environment that is offline count as failed. The numbers go back {data.kept_days} days.</p>
    </>
  );
}

/** The numbers in the place they will have. */
function Coming() {
  return (
    <>
      <Figures>{["Requests", "Half answered within", "Failed", "Turned away"].map((label) => <FigureCard key={label} label={label} shown={null} loading />)}</Figures>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3 lg:grid-cols-2">{["Requests", "Time until the answer"].map((title) => <ChartFrame key={title} title={title} height={220} loading>{null}</ChartFrame>)}</div>
    </>
  );
}

/** Where answers fail, since when, and which release was online then. */
function Failing({ site, data, onNavigate }: { site: Site; data: TrafficFigures; onNavigate: Navigate }) {
  const f = data.failing;
  if (!f) return null;
  const requests = data.environments[f.environment]?.requests ?? data.total.requests;
  return (
    <Note tone="error" title={`${sayCount(f.failed)} requests to ${f.environment} failed since ${sayWhen(new Date(f.since))}.`}>
      <p>
        That is {formatShare(f.failed, Math.max(requests, f.failed))} of its requests in this time.
        {f.release ? <> <PageLink to={toRelease(site.name, f.release)} onNavigate={onNavigate} className="inline underline underline-offset-2 max-md:min-h-0">Release {sayCount(f.release)}</PageLink> was online then.</> : null}
      </p>
    </Note>
  );
}

const SLOW_MS = 1000;
const TIMES_SLOWER = 2;

function Slow({ total, before }: { total: TrafficTotals; before?: TrafficTotals }) {
  const [now, was] = [total.p95_ms, before?.p95_ms];
  if (now === undefined || was === undefined || now < SLOW_MS || now < was * TIMES_SLOWER) return null;
  return <Note tone="warn" title="The site is slower than before.">One in 20 requests takes longer than {formatTook(now)}. In the time before, it was {formatTook(was)}. Large pictures are a common reason.</Note>;
}
