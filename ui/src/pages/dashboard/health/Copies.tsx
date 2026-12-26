import * as React from "react";

import { useCopyHistory, type HealthCopy } from "@/api/admin/hooks/dashboard";
import { Button } from "@/components/ui/button";
import { ChartFrame } from "@/components/ui/chart";
import { Chart } from "@/components/ui/chart-plot";
import { NotLoaded } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { byteTicks, formatBytesAxis, formatCount } from "@/lib/chart";
import { forEach, momentsFrom } from "@/lib/chartTime";
import { formatBytes } from "@/lib/format";
import type { Tone } from "@/lib/status";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { TWO } from "../Numbers";
import { minutesSince, sayLength } from "./length";

const FIRST = 5;

function stateOf({ state, started_at }: HealthCopy): { word: string; tone: Tone } {
  if (state === "memory") return { word: "Memory is almost full", tone: "bad" };
  if (state === "restarted") return { word: `Restarted ${plural(minutesSince(started_at), "minute")} ago`, tone: "warn" };
  return { word: "Running", tone: "ok" };
}

const fill = (share: number) => (share > 0.9 ? "bg-destructive" : share > 0.8 ? "bg-warn" : "bg-primary");

function Meter({ label, value, limit, says }: { label: string; value: number; limit: number; says: string }) {
  const share = Math.min(1, value / limit);
  return (
    <div role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)} aria-valuetext={says} className="mt-1 h-1.5 overflow-hidden rounded-full bg-muted">
      <div className={cn("h-full rounded-full", fill(share))} style={{ width: `${share * 100}%` }} />
    </div>
  );
}

function Used({ label, value, limit, format, unit = "" }: { label: string; value?: number; limit?: number; format: (n: number) => string; unit?: string }) {
  if (value === undefined) return <span className="text-muted-foreground">Not measured</span>;
  if (!limit) return <>{format(value)}{unit} <span className="text-muted-foreground">No limit is set</span></>;
  const says = `${format(value)} of ${format(limit)}${unit}`;
  return <>{says}<Meter label={label} value={value} limit={limit} says={says} /></>;
}

const cores = (n: number) => String(Math.round(n * 10) / 10);

const Fact = ({ label, children }: { label: string; children: React.ReactNode }) => <div className="min-w-0"><dt className="text-xs text-muted-foreground">{label}</dt><dd>{children}</dd></div>;

/** The end of a copy's name tells it from the others, so that is what stands out. */
export function CopyName({ name }: { name: string }) {
  const [, start = "", end = name] = /^(.*-)([a-z0-9]+)$/.exec(name) ?? [];
  return <span className="font-mono text-code wrap-anywhere"><span className="text-muted-foreground">{start}</span><b className="font-semibold">{end}</b></span>;
}

function History({ copy, at, period }: { copy: HealthCopy; at: string; period: string }) {
  const { data, isPending, isError, refetch } = useCopyHistory(copy.name, at);
  if (isError) return <NotLoaded small what="What was measured of this copy" onRetry={() => void refetch()} />;
  if (isPending) return <div className={TWO}>{["Memory", "Processor"].map((title) => <ChartFrame key={title} title={title} height={150} loading>{null}</ChartFrame>)}</div>;
  const { moments, step } = momentsFrom(data.steps.map((s) => s.at));
  const shared = { kind: "lines", moments, step, period, height: 150, nothing: { word: "nothing", some: "Where there is no line, it was not running.", all: "It was not running." } } as const;
  return (
    <>
      <div className={TWO}>
        <Chart {...shared} title="Memory" sub={forEach(step)} format={formatBytes} axis={formatBytesAxis} scale={byteTicks}
          limit={copy.memory_limit_bytes ? { value: copy.memory_limit_bytes, label: `Limit: ${formatBytes(copy.memory_limit_bytes)}` } : undefined}
          series={[{ name: "Memory", tone: 1, values: data.steps.map((s) => s.memory_bytes ?? null), overall: copy.memory_bytes ?? null }]} />
        <Chart {...shared} title="Processor" sub={`Cores in use${copy.cpu_limit ? `, of ${cores(copy.cpu_limit)}` : ""}, ${forEach(step).toLowerCase()}`} format={cores}
          series={[{ name: "Processor", tone: 1, values: data.steps.map((s) => s.cpu ?? null), overall: copy.cpu ?? null }]} />
      </div>
      {copy.heap_bytes !== undefined && copy.goroutines !== undefined && (
        <p className="text-xs text-muted-foreground">For support: {formatBytes(copy.heap_bytes)} of the memory is in use by the program itself, and {plural(copy.goroutines, "small task runs", "small tasks run")} in it.</p>
      )}
    </>
  );
}

function Copy({ copy, at, period }: { copy: HealthCopy; at: string; period: string }) {
  const [open, setOpen] = React.useState(false);
  const { word, tone } = stateOf(copy);
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] gap-2 border-t py-3 first:border-t-0 last:pb-0">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1"><CopyName name={copy.name} /><Status word={word} tone={tone} /></div>
      <dl className="grid grid-cols-2 gap-x-6 gap-y-2 lg:grid-cols-4">
        <Fact label="Running for">{sayLength(minutesSince(copy.started_at))}{copy.version && <span className="block text-xs text-muted-foreground">Version {copy.version.replace(/^v/, "")}</span>}</Fact>
        <Fact label="Processor"><Used label="Processor" value={copy.cpu} limit={copy.cpu_limit} format={cores} unit=" cores" /></Fact>
        <Fact label="Memory"><Used label="Memory" value={copy.memory_bytes} limit={copy.memory_limit_bytes} format={formatBytes} /></Fact>
        <Fact label="Calls it answers now">{copy.busy ? formatCount(copy.busy) : "None"}</Fact>
      </dl>
      <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={open} aria-label={`${open ? "Hide the charts of" : "Show how it changed:"} ${copy.name}`} onClick={() => setOpen(!open)}>{open ? "Hide the charts" : "Show how it changed"}</Button>
      {open && <History copy={copy} at={at} period={period} />}
    </li>
  );
}

function sayAll(copies: HealthCopy[], bad: number): string {
  const well = copies.length - bad;
  if (bad > 1 && well === 0) return "All need attention";
  if (bad > 0) return `${bad} ${bad === 1 ? "needs" : "need"} attention, ${well} ${well === 1 ? "is" : "are"} well`;
  return copies.length === 1 ? "One copy answers everyone. If it stops, the portal cannot be reached." : "All are well. They share the work, so one can stop without a break.";
}

/** Every copy of the platform that runs now, those that need attention first. */
export function Copies({ copies, at, period }: { copies: HealthCopy[]; at: string; period: string }) {
  const [all, setAll] = React.useState(false);
  const needs = copies.filter((c) => c.state !== "running");
  const sorted = [...needs, ...copies.filter((c) => c.state === "running")];
  if (copies.length === 0) {
    return (
      <ChartFrame title="Running copies" height={260}>
        <p><b className="font-semibold">No copy has reported in the last few minutes.</b> This page was answered by one, so the platform runs. The metrics server may not reach it.</p>
      </ChartFrame>
    );
  }
  return (
    <ChartFrame title={`Running copies: ${copies.length}`} sub={sayAll(copies, needs.length)} height={260}>
      <ul>{(all ? sorted : sorted.slice(0, FIRST)).map((c) => <Copy key={c.name} copy={c} at={at} period={period} />)}</ul>
      {copies.length > FIRST && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${copies.length}`}</Button>}
    </ChartFrame>
  );
}
