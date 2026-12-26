import { useState, type ReactNode } from "react";
import { X } from "lucide-react";

import type { FlowGraph } from "@/api/automations/flow";
import { useRuns } from "@/api/automations/runs";
import { Button, IconButton } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { ItemLink } from "@/components/ui/values";
import { EMPTY_LIST } from "@/lib/list";
import { sayCount, sayDuration, sayWhen } from "@/lib/values";
import { sayLast } from "../list/listWords";
import type { One } from "../page/useOne";
import { linkTo, toLine, toRun } from "../routes";
import { sayResult } from "../runs/runWords";
import type { StepLine } from "./lines";
import { InRun, sayTook } from "./InRun";
import { failedAt } from "./runOnSteps";
import { startsOf } from "./startWords";
import { wordsOf } from "./stepWords";
import type { Flow, Told } from "./told";
import type { Thing } from "./things";

// What stands beside the steps: the automation, or the selected step.

const Facts = ({ children }: { children: ReactNode }) => <dl className="mt-2.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5 gap-y-1">{children}</dl>;
const Fact = ({ label, children }: { label: string; children: ReactNode }) => <><dt className="text-muted-foreground">{label}</dt><dd className="min-w-0 wrap-anywhere">{children}</dd></>;
const TITLE = "text-base font-semibold wrap-anywhere";
const FEW = 5;
/** Of a long function only the lines of the call are shown. */
const MOST_LINES = 40;

function LastRuns({ one: { id, base, go } }: { one: One }) {
  const { rows, query } = useRuns(EMPTY_LIST, id);
  if (query.data && rows.length === 0) return null;
  return (
    <>
      <h3 className="mt-4 mb-1 font-semibold">Last runs</h3>
      <ul>
        {query.data ? rows.slice(0, FEW).map((r) => {
          const to = toRun(id, r.id, base);
          return <li key={r.id} className="py-1"><ItemLink name={`${sayWhen(new Date(r.started_at ?? r.created_at))}, ${sayResult(r).toLowerCase()}`} href={linkTo(to)} onOpen={() => go(to)} /></li>;
        }) : Array.from({ length: FEW }, (_, i) => <li key={i} className="py-1"><Skeleton className="my-1 h-3 w-3/5" /></li>)}
      </ul>
    </>
  );
}

/** What is known about the automation, while no step is selected. */
export function AboutAutomation({ one, hint }: { one: One; hint: boolean }) {
  const { row, can } = one;
  const last = sayLast(row);
  const { started_at: from, finished_at: to } = row.last_run ?? {};
  return (
    <>
      <h2 className={TITLE}>About this automation</h2>
      <Facts>
        <Fact label="Last run"><span className={last.tone === "bad" ? "text-destructive" : undefined}>{last.text}</span></Fact>
        {from && to && <Fact label="Took">{sayDuration(new Date(to).getTime() - new Date(from).getTime())}</Fact>}
        <Fact label="Starts"><ul>{startsOf(row).map((s) => <li key={s}>{s}</li>)}</ul></Fact>
        <Fact label="Version">{sayCount(row.version)}, saved {sayWhen(new Date(row.updated_at))}</Fact>
      </Facts>
      {can && row.last_run && <LastRuns one={one} />}
      {hint && <p className="mt-4 text-xs text-muted-foreground">Select a step to see its details.</p>}
    </>
  );
}

/** The function around a line, or the lines of the call where the function is long. */
function codeOf(source: string, { structure }: FlowGraph, { item: { step } }: StepLine) {
  const end = Math.max(step.end_line ?? step.line, step.line);
  const fn = (structure?.functions ?? []).filter((f) => f.line <= step.line && f.end_line >= end).sort((a, b) => b.line - a.line)[0];
  const [from, to] = fn && fn.end_line - fn.line < MOST_LINES ? [fn.line, fn.end_line] : [step.line, end];
  return { name: fn?.name, from, to, text: source.split("\n").slice(from - 1, to).join("\n") };
}

function Code({ told: { one, graph, version }, line }: { told: Told; line: StepLine }) {
  const [open, setOpen] = useState(false);
  const { step } = line.item;
  if (!step.line) return null;
  const go = () => one.go(toLine(one, step.line, version));
  // Only the code of the version that runs now is here.
  if (version !== one.full.contract.version) return <div className="mt-3"><Button type="button" variant="link" className="px-0" onClick={go}>Show the code of version {sayCount(version)}</Button></div>;
  const { name, from, to, text } = codeOf(one.full.source, graph, line);
  return (
    <div className="mt-3 grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <div><Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the code" : "Show the code"}</Button></div>
      {open && (
        <>
          <p className="text-xs text-muted-foreground">{name && <><code className="font-mono text-code">{name}</code>, </>}{from === to ? `line ${sayCount(from)}` : `lines ${sayCount(from)} to ${sayCount(to)}`}</p>
          <pre tabIndex={0} aria-label="Code of this step" className="overflow-x-auto rounded-sm border bg-background p-2.5 font-mono text-code outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{text}</pre>
          <div><Button type="button" variant="link" className="px-0" onClick={go}>Open line {sayCount(step.line)} in Code</Button></div>
        </>
      )}
    </div>
  );
}

const names = (things: Thing[]) => <ul>{things.map((t) => <li key={t.note + t.name}>{t.name} <span className="text-xs text-muted-foreground">{t.note}</span></li>)}</ul>;

/** The values of a run that the step uses, by the names of the run form. */
const valuesOf = ({ graph, one }: Told, id: string) => (graph.params ?? []).filter((p) => p.reaches?.includes(id)).map((p) => one.full.contract.params?.find((q) => q.name === p.name)?.label || p.name);

/** Why the run stopped at this step, if it did. */
const whyFailed = (run: Told["run"], id: string) => (run && failedAt(run) === id ? run.nodes[id]?.error || run.error : undefined);

function FactsOf({ told, line }: { told: Told; line: StepLine }) {
  const does = wordsOf(line.item.step, told.names).name;
  const values = valuesOf(told, line.id);
  const did = told.run?.nodes[line.id];
  return (
    <Facts>
      {does !== line.says && <Fact label="Does">{does}</Fact>}
      {line.when.length > 0 && <Fact label="Runs">{line.when.join(", ")}</Fact>}
      {line.loops.length > 0 && <Fact label="Repeats">{line.loops.join(", ")}</Fact>}
      {line.reads.length > 0 && <Fact label="Reads">{names(line.reads)}</Fact>}
      {line.writes.length > 0 && <Fact label="Writes">{names(line.writes)}</Fact>}
      {values.length > 0 && <Fact label="Uses">{values.map((v) => `“${v}”`).join(", ")}</Fact>}
      {did?.calls ? <Fact label="Took">{sayTook(did)}</Fact> : null}
    </Facts>
  );
}

export function StepFacts({ told, line }: { told: Told; line: StepLine }) {
  const { run, chosen } = told;
  const why = whyFailed(run, line.id);
  return (
    <>
      <p className="wrap-anywhere">{line.says}</p>
      {why && <Note tone="error" title="Why it failed" className="mt-2.5"><span className="whitespace-pre-wrap">{why}</span></Note>}
      <FactsOf told={told} line={line} />
      {run && chosen && <InRun key={line.id} step={line.id} run={run} />}
      <Code key={`code-${line.id}`} told={told} line={line} />
    </>
  );
}

export function StepSide({ told, line, flow }: { told: Told; line: StepLine; flow: Flow }) {
  const close = () => {
    flow.select(undefined);
    document.getElementById(`step-${line.id}`)?.focus();
  };
  return (
    <>
      <div className="flex items-start gap-2"><h2 className={`${TITLE} flex-1`}>Step {sayCount(line.item.no)}</h2><IconButton label="Close the step" className="-my-1" onClick={close}><X aria-hidden /></IconButton></div>
      <StepFacts told={told} line={line} />
    </>
  );
}
