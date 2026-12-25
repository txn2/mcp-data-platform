import { useEffect, useRef, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, X } from "lucide-react";

import type { FlowGraph, FlowStep, RunFlow, StepRun, StepWords, TimedCall } from "@/api/automations/flow";
import { Button, IconButton } from "@/components/ui/button";
import { TextBox } from "@/components/ui/document-parts";
import { Note } from "@/components/ui/say";
import { plural, sayCount, sayDuration, sayWhen } from "@/lib/values";
import type { One } from "../page/useOne";
import { callsOf, failedAt, isGoing, isPlaced, stepNow } from "./runOnSteps";
import { DOES, doesOf, wordsOf } from "./stepWords";

export interface Detailed {
  one: One;
  /** The version whose steps are shown. */
  version: number;
  graph: FlowGraph;
  names: Record<string, StepWords> | undefined;
  run?: RunFlow;
  /** When that run started. */
  at?: string;
  numbers: ReadonlyMap<string, number>;
  onChoose: (step: string) => void;
  onLine: (line: number) => void;
}

const MOST = 8;

const Row = ({ label, children }: { label: string; children: ReactNode }) => <div className="grid grid-cols-[7.5rem_minmax(0,1fr)] gap-2 py-1"><dt className="text-muted-foreground">{label}</dt><dd className="min-w-0 wrap-anywhere">{children}</dd></div>;

function Steps({ of: { graph, names, numbers, onChoose }, ids }: { of: Detailed; ids: string[] }) {
  const steps = ids.flatMap((id) => graph.nodes.find((n) => n.id === id) ?? []);
  return (
    <>
      {steps.slice(0, MOST).map((s) => <div key={s.id}><Button type="button" variant="link" wrap className="h-auto px-0 text-left max-md:min-h-11" onClick={() => onChoose(s.id)}>{numbers.has(s.id) && `${sayCount(numbers.get(s.id)!)}. `}{wordsOf(s, names).name}</Button></div>)}
      {steps.length > MOST && `and ${sayCount(steps.length - MOST)} more`}
    </>
  );
}

/** What it is given, and what is done with its result. */
function Around({ step, of }: { step: FlowStep; of: Detailed }) {
  const { graph, one } = of;
  const data = graph.edges.filter((e) => !e.kind || e.kind === "data");
  const from = data.filter((e) => e.to === step.id);
  const to = data.filter((e) => e.from === step.id);
  const through = [...new Set(from.flatMap((e) => e.via ?? []))];
  const labels = (graph.params ?? []).filter((p) => p.reaches?.includes(step.id)).map((p) => one.full.contract.params?.find((q) => q.name === p.name)?.label || p.name);
  const { on } = wordsOf(step, of.names);
  return (
    <dl>
      {on && <Row label={DOES[doesOf(step)].where}>{on}</Row>}
      {labels.length > 0 && <Row label="Uses values">{labels.map((l) => `“${l}”`).join(", ")}</Row>}
      {from.length > 0 && <Row label="Uses the result of"><Steps of={of} ids={from.map((e) => e.from)} />{through.length > 0 && <span className="text-muted-foreground">Changed on the way by {through.map((t, i) => <span key={t}>{i > 0 && " and "}<code className="font-mono text-code">{t}</code></span>)}</span>}</Row>}
      {to.length > 0 && <Row label="Its result is used by"><Steps of={of} ids={to.map((e) => e.to)} /></Row>}
    </dl>
  );
}

const pretty = (text: string) => {
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    // It was cut, or it is not JSON.
    return text;
  }
};

const sayWrong = ({ success, planned, error }: TimedCall) => (success === false && !planned ? ` It failed${error ? `: “${error}”` : ""}.` : "");
const sayCall = (c: TimedCall) => (c.planned ? "It was planned and not sent." : `Sent ${sayDuration(c.start_ms)} after the start. It took ${sayDuration(c.duration_ms)}.${sayWrong(c)}`);

function Call({ call }: { call: TimedCall }) {
  return (
    <>
      <p className="wrap-anywhere">{sayCall(call)}</p>
      {call.response_chars ? <p>Answer: {plural(call.response_chars, "character")}.</p> : null}
      {call.arguments && (
        <>
          <h4 className="font-semibold">What was sent</h4>
          <TextBox label="What was sent"><code className="font-mono text-code">{pretty(call.arguments)}</code></TextBox>
          {call.arguments_truncated && <p className="text-xs text-muted-foreground">Only the first 2 KB are kept.</p>}
        </>
      )}
    </>
  );
}

/** One call after the other: when it was sent, what was sent, and how long it took. */
function Calls({ calls }: { calls: TimedCall[] }) {
  const last = calls.length - 1;
  const failed = calls.findIndex((c) => c.success === false);
  const [at, setAt] = useState(calls[last]!.success === false ? last : 0);
  if (last === 0) return <Call call={calls[0]!} />;
  return (
    <>
      <h4 className="font-semibold" aria-live="polite">Call {sayCount(at + 1)} of {sayCount(calls.length)}</h4>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" disabled={at === 0} onClick={() => setAt(at - 1)}><ChevronLeft aria-hidden />Previous</Button>
        <Button type="button" variant="outline" disabled={at >= last} onClick={() => setAt(at + 1)}>Next<ChevronRight aria-hidden /></Button>
        {failed >= 0 && failed !== at && <Button type="button" variant="link" onClick={() => setAt(failed)}>Show the failed call</Button>}
      </div>
      <Call call={calls[at] ?? calls[last]!} />
    </>
  );
}

const sayCalls = (calls: number, ms: number) => (calls === 1 ? `Called once, ${sayDuration(ms)}.` : `Called ${sayCount(calls)} times, ${sayDuration(ms)} in all, ${sayDuration(ms / calls)} each.`);

/** Calls that failed and were sent again. */
const Again = ({ did: { failed_calls: n = 0, last_error: error } }: { did: StepRun }) => (n > 0 ? <p className="text-muted-foreground wrap-anywhere">{plural(n, "call")} failed{error ? `: “${error}”` : ""}. The run went on.</p> : null);

function Did({ step, run, did }: { step: FlowStep; run: RunFlow; did: StepRun }) {
  const bad = failedAt(run) === step.id;
  const calls = callsOf(step.id, run);
  const said = did.error || run.error;
  return (
    <>
      {did.calls ? <p>{sayCalls(did.calls, did.duration_ms ?? 0)}{stepNow(run) === step.id && " It is not finished."}</p> : null}
      {bad ? said && <Note tone="error"><span className="whitespace-pre-wrap wrap-anywhere">{said}</span></Note> : <Again did={did} />}
      {calls.length > 0 && <Calls key={step.id} calls={calls} />}
    </>
  );
}

function InRun({ step, run, at }: { step: FlowStep; run: RunFlow; at?: string }) {
  const did = run.nodes[step.id];
  const came = did?.reached || failedAt(run) === step.id;
  return (
    <>
      <h4 className="font-semibold">{at ? `In the run of ${sayWhen(new Date(at))}` : "In the run"}</h4>
      {came ? <Did step={step} run={run} did={did ?? {}} /> : <p>{isGoing(run) ? "The run has not reached this step yet." : "The run did not reach this step."}</p>}
    </>
  );
}

function InCode({ step, of: { one, version, onLine } }: { step: FlowStep; of: Detailed }) {
  const same = version === one.full.contract.version;
  const lines = same ? one.full.source.split("\n").slice(step.line - 1, Math.min(step.end_line ?? step.line, step.line + 5)).join("\n") : "";
  if (!step.line) return null;
  return (
    <>
      <h4 className="font-semibold">In the code</h4>
      {lines && <TextBox label="In the code"><code className="font-mono text-code">{lines}</code></TextBox>}
      <div><Button type="button" variant="outline" onClick={() => onLine(step.line)}>Show line {sayCount(step.line)} {same ? "in Source" : `of version ${sayCount(version)}`}</Button></div>
    </>
  );
}

/** What is known about one step, and what it did in the chosen run. */
export function StepDetail({ step, of, focus, onClose }: { step: FlowStep; of: Detailed; /** The cursor goes to it, where it stands far from what was pressed. */ focus: boolean; onClose: () => void }) {
  const heading = useRef<HTMLHeadingElement>(null);
  const { run } = of;
  useEffect(() => {
    if (!focus) return;
    heading.current?.focus();
    heading.current?.scrollIntoView?.({ block: "nearest" });
  }, [focus, step.id]);
  const no = of.numbers.get(step.id);
  return (
    <section aria-label={`Step ${no}`} className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start rounded-lg border bg-card">
      <div className="flex items-start justify-between gap-2 border-b px-3.5 py-2.5">
        <h3 ref={heading} tabIndex={-1} className="min-w-0 py-1 text-base font-semibold wrap-anywhere outline-none">{no && `${sayCount(no)}. `}{wordsOf(step, of.names).name}</h3>
        <IconButton label="Close the step" onClick={onClose}><X aria-hidden /></IconButton>
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5 p-3.5">
        {step.purpose && <p className="wrap-anywhere">{step.purpose}</p>}
        <Around step={step} of={of} />
        {run && isPlaced(run) && <InRun key={step.id} step={step} run={run} at={of.at} />}
        <InCode step={step} of={of} />
      </div>
    </section>
  );
}
