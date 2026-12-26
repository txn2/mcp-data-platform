import { useRef } from "react";
import { SearchX } from "lucide-react";

import { useEndpointNumbers, type EndpointNumbers, type Lately } from "@/api/automations/endpoints";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { Figure, Figures } from "@/components/ui/figure";
import { Loading, NotLoaded, Note, Say } from "@/components/ui/say";
import { goBack } from "@/lib/goBack";
import { formatShare } from "@/lib/chart";
import { momentsFrom, sayRange } from "@/lib/chartTime";
import { plural, sayDuration, sayWhen } from "@/lib/values";
import { useOnOff } from "../parts/useOnOff";
import { useParams } from "../parts/useParams";
import { usePeople } from "../parts/useYou";
import { ADMIN, ENDPOINTS_PAGE, toHandler } from "../routes";
import { whyNot, type Navigate } from "../words";
import { Refusals, Rules } from "./Around";
import { sayCaller } from "./endpointWords";
import { EndpointHead } from "./EndpointHead";
import { Failures } from "./Failures";
import { LatelySwitch } from "./LatelySwitch";

// How one address does: who calls it, what fails and what is turned away (#3404).

const PAIR = "grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)]";

interface PartProps {
  of: EndpointNumbers;
  period: string;
}

function Totals({ of: { now, before, endpoint, callers } }: PartProps) {
  const from = endpoint.access === "authenticated" && callers.length > 0 ? `From ${callers.length === 10 ? "10 callers or more" : plural(callers.length, "caller")}. ` : "";
  const share = now.requests > 0 && now.failed > 0 ? `${formatShare(now.failed, now.requests)} of all requests` : undefined;
  return (
    <Figures>
      <Figure label="Requests" value={now.requests} before={before.requests} of={now.last_at && `${from}The last one came ${sayWhen(new Date(now.last_at))}`} />
      <Figure label="Failed" value={now.failed} before={before.failed} good="down" of={share} />
      <Figure label="Refused" value={now.refused} before={before.refused} good="down" of="Not included in “Requests”" />
      <Figure label="Half answered within" value={now.half_ms ?? null} before={before.half_ms ?? null} good="down" words={["slower", "faster"]} format={sayDuration} none="No requests" why="There is no time to show." of={now.most_ms !== undefined && `95% within ${sayDuration(now.most_ms)}`} />
    </Figures>
  );
}

function OverTime({ of: { steps }, period }: PartProps) {
  const { moments, step } = momentsFrom(steps.map((s) => s.start));
  return (
    <Chart
      kind="bars"
      title="Requests over time"
      sub={`For each ${step}, by result`}
      moments={moments}
      step={step}
      period={period}
      series={[
        { name: "Answered", tone: 1, values: steps.map((s) => s.answered) },
        { name: "Mistake in the request", tone: "warn", values: steps.map((s) => s.mistakes) },
        { name: "Failed", tone: "error", values: steps.map((s) => s.failed) },
        { name: "Refused", tone: "other", values: steps.map((s) => s.refused) },
      ]}
    />
  );
}

/** What has to be known before the numbers. */
function Standing({ of: { endpoint, now, failures }, onFailures }: { of: EndpointNumbers; onFailures: () => void }) {
  if (!endpoint.enabled) return <Note tone="warn" title="This endpoint is off">{endpoint.form ? "People cannot open or send the form." : "Every request gets the answer “404 Not found”."}</Note>;
  if (now.requests < 2 || now.failed < now.requests) return null;
  const newest = failures.reduce<(typeof failures)[number] | undefined>((a, f) => (!a || f.last_at > a.last_at ? f : a), undefined);
  return (
    <Note tone="error" title={`All ${plural(now.requests, "request")} failed`}>
      {newest && <>The newest message: {newest.message.slice(0, 140)}. </>}
      <Button type="button" variant="link" className="px-0" onClick={onFailures}>Show the failed requests</Button>
    </Note>
  );
}

function Missing({ name, error, onRetry, onNavigate }: { name: string; error: unknown; onRetry: () => void; onNavigate: Navigate }) {
  const gone = (error as { status?: number }).status === 404;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <PageHeader backLabel="Endpoints" onBack={() => goBack(onNavigate, ENDPOINTS_PAGE)} title="Endpoint" />
      {gone
        ? <Say icon={SearchX} title="This endpoint does not exist" actions={<Button type="button" onClick={() => onNavigate(ENDPOINTS_PAGE)}>Show all endpoints</Button>}>There is no endpoint with the address <span className="font-mono wrap-anywhere">/endpoints/{name}</span>. It was deleted or its address was changed.</Say>
        : <NotLoaded what="The endpoint" still={`${whyNot(error)} The endpoint itself is not affected.`} onRetry={onRetry} />}
    </div>
  );
}

function Everything({ of, at, onAt, stale, onNavigate }: { of: EndpointNumbers; at: Lately; onAt: (at: Lately) => void; stale: boolean; onNavigate: Navigate }) {
  const failures = useRef<HTMLHeadingElement>(null);
  const { turn, question } = useOnOff("endpoint");
  const nameOf = usePeople([of.endpoint.automation.owner, ...of.callers.map((c) => c.caller).filter((c) => c.includes("@"))]);
  const { endpoint, now, callers } = of;
  const period = sayRange({ key: at }, "");
  const onSettings = () => onNavigate(toHandler(endpoint.automation.id, endpoint.id, ADMIN));
  const show = () => { failures.current?.scrollIntoView({ block: "start" }); failures.current?.focus({ preventScroll: true }); };
  const signedIn = endpoint.access === "authenticated";
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <EndpointHead of={of} nameOf={nameOf} turn={turn} period={period} onSettings={onSettings} onNavigate={onNavigate} />
      {stale && <Note tone="warn">The numbers could not be read again. These are from before.</Note>}
      <Standing of={of} onFailures={show} />
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1"><LatelySwitch at={at} onChange={onAt} /><span className="text-xs text-muted-foreground">Compared with the {at === "7d" ? "7 days" : "24 hours"} before</span></div>
      <Totals of={of} period={period} />
      <div className={PAIR}>
        {now.requests + now.refused > 0 ? <OverTime of={of} period={period} /> : <NoRequests onWeek={at === "24h" ? () => onAt("7d") : undefined} />}
        <Refusals of={of} period={period} onSettings={onSettings} />
      </div>
      <Failures of={of} titleRef={failures} onNavigate={onNavigate} />
      <div className={signedIn ? PAIR : undefined}>
        {signedIn && <Breakdown title="Who calls it most" sub={`${period}. The first 10 at most.`} first={5} whole={now.requests} none="Nobody called this endpoint in this time." rows={callers.map((c) => ({ key: c.caller, name: c.caller.includes("@") ? nameOf(c.caller) : sayCaller(c.caller), value: c.requests }))} />}
        <Rules of={of} onSettings={onSettings} />
      </div>
      {question}
    </div>
  );
}

const NoRequests = ({ onWeek }: { onWeek?: () => void }) => (
  <Say title="There were no requests in this time" actions={onWeek && <Button type="button" variant="outline" onClick={onWeek}>Show 7 days</Button>} className="rounded-lg border bg-card p-3.5" />
);

export function EndpointPage({ name, currentPath, onNavigate }: { name: string; currentPath: string; onNavigate: Navigate }) {
  const { get, set } = useParams(currentPath, onNavigate);
  const at: Lately = get("at") === "7d" ? "7d" : "24h";
  const { data, error, isError, refetch } = useEndpointNumbers(name, at);
  if (!data && error) return <Missing name={name} error={error} onRetry={() => void refetch()} onNavigate={onNavigate} />;
  if (!data) return <div className="grid gap-4"><PageHeader backLabel="Endpoints" onBack={() => goBack(onNavigate, ENDPOINTS_PAGE)} title={<span className="font-mono">/endpoints/{name}</span>} /><Loading label="Loading the endpoint" /></div>;
  return <Everything of={data} at={at} onAt={(next) => set({ at: next === "7d" ? "7d" : null })} stale={isError} onNavigate={onNavigate} />;
}
