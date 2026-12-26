import type { ReactNode } from "react";

import { useHandlerFailures, type ConnectionHandler, type HandlerFailure } from "@/api/admin/hooks/connectionHandlers";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { JsonBlock } from "@/components/ui/json";
import { Fact, Facts, When } from "@/components/ui/values";
import { listed } from "@/lib/peopleWords";
import { sayCount } from "@/lib/values";
import { toAutomation } from "@/pages/automations/routes";
import { InnerLink } from "../InnerLink";
import { Few, Loaded } from "../parts";
import { activityOf, automationName, isOnOthers, sayCondition, sayFailed, sayLast, sayPersona, versionsOf } from "./words";

const codes = (names: string[]) => <span className="font-mono text-code">{names.join(", ")}</span>;

const seconds = (ms: number) => `${ms / 1000} ${ms === 1000 ? "second" : "seconds"}`;

const ON_FAILURE: Record<string, string> = {
  hold: "the call waits for an administrator",
  deny: "the call is rejected",
  fail: "the call fails",
  original: "the original response is returned",
};

const sayValue = (value: unknown) => (typeof value === "string" ? value : JSON.stringify(value));

function sayPlan({ plan, plan_margin }: ConnectionHandler): string {
  if (!plan) return "Each call";
  return `Whole run. A second run can send ${plan_margin ?? 0}% more`;
}

/** Which calls it works on. */
function matchOf(h: ConnectionHandler, nameOf: (email: string) => string): [string, ReactNode][] {
  const people = [...(h.personas ?? []).map(sayPersona), ...(h.users ?? []).map(nameOf)];
  return [
    ["Connections", isOnOthers(h) && <>All connections with a name like {codes([h.connection])}</>],
    ["Operations", h.operations?.length ? codes(h.operations) : "All calls"],
    ["Conditions", h.conditions.length > 0 && listed(h.conditions.map(sayCondition))],
    ["People", people.length ? listed(people) : "Everyone, including administrators and automations"],
  ];
}

/** What it does with them. */
function settingsOf(h: ConnectionHandler): [string, ReactNode][] {
  const values = Object.entries(h.args ?? {});
  return [
    ["Count", h.items_path && <>Each entry of {codes([h.items_path])}</>],
    ["Calls of automations", h.kind === "policy" && sayPlan(h)],
    ["Protected fields", Boolean(h.protected?.length) && codes(h.protected ?? [])],
    ["Timeout", h.kind !== "watch" && `${seconds(h.timeout_ms)}. If it fails or times out, ${ON_FAILURE[h.on_failure] ?? h.on_failure}`],
    ["Parameters", values.length > 0 && values.map(([k, v]) => `${k}: ${sayValue(v)}`).join(". ")],
  ];
}

function sayTimes({ stats, kind }: ConnectionHandler): string {
  if (kind === "watch" || !stats?.matched || !stats.p50_ms) return "";
  return `. Median: ${sayCount(Math.round(stats.p50_ms))} ms. 99th percentile: ${sayCount(Math.round(stats.p99_ms))} ms`;
}

function Version({ handler: h }: { handler: ConnectionHandler }) {
  const { runs } = versionsOf(h);
  if (!runs) return <>None approved yet</>;
  return <>{sayCount(runs)}{h.approved_by && <>, approved by <Person email={h.approved_by} />. It runs with the permissions of this person</>}</>;
}

function Failure({ failure: f }: { failure: HandlerFailure }) {
  return (
    <li className="grid gap-1 border-b py-2 last:border-b-0">
      <span className="flex flex-wrap items-center gap-x-2 text-muted-foreground"><When at={f.at} /> <Person email={f.user} /> <span>Version {f.version}, {sayCount(f.duration_ms)} ms</span></span>
      <span className="wrap-anywhere text-destructive">{f.error}</span>
      {f.prints && <pre className="font-mono text-code whitespace-pre-wrap wrap-anywhere text-muted-foreground">{f.prints}</pre>}
      <JsonBlock title="Call" value={f.call} />
    </li>
  );
}

function Failures({ handler: h }: { handler: ConnectionHandler }) {
  const read = useHandlerFailures(h.handler, h.kind !== "watch");
  if (h.kind === "watch") return null;
  return (
    <section aria-label="Failures" className="grid gap-1">
      <h3 className="font-semibold">Failures in the last 7 days</h3>
      <Loaded from={read} what="The failures">
        {(failures) => (failures.length === 0 ? <p className="text-muted-foreground">None.</p> : (
          <>
            <p>{sayFailed(h)}</p>
            <Few items={failures} few={3} label="Failures" idOf={(f) => f.id}>{(f) => <Failure failure={f} />}</Few>
          </>
        ))}
      </Loaded>
    </section>
  );
}

/** Everything about a handler, under its row. */
export function HandlerDetails({ handler: h, connection, nameOf, onAsk, go }: { handler: ConnectionHandler; connection: string; nameOf: (email: string) => string; onAsk: (question: "change") => void; go: (path: string) => void }) {
  const facts: [string, ReactNode][] = [
    ["Automation", <InnerLink key="a" to={toAutomation(h.script_id)} go={go}>{automationName(h)}</InnerLink>],
    ...matchOf(h, nameOf),
    ...settingsOf(h),
    ["Version", <Version key="v" handler={h} />],
    ["Last 24 hours", `${sayLast(h)}${sayTimes(h)}`],
    ["Added", (h.created_at || h.created_by) && <>{h.created_at && <When at={h.created_at} />} {h.created_by && <>by <Person email={h.created_by} /></>}</>],
  ];
  return (
    <div className="grid gap-3 pb-2 md:pl-7">
      <Facts>{facts.filter(([, value]) => value).map(([label, value]) => <Fact key={label} label={label}>{value}</Fact>)}</Facts>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => onAsk("change")}>Edit…</Button>
        {Boolean(h.stats?.matched) && <Button type="button" variant="outline" onClick={() => go(activityOf(h, connection))}>{h.kind === "watch" ? "View runs" : "View calls"}</Button>}
      </div>
      <Failures handler={h} />
    </div>
  );
}
