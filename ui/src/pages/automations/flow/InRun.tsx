import { useState } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";

import type { RunFlow, StepRun, TimedCall } from "@/api/automations/flow";
import { Button } from "@/components/ui/button";
import { TextBox } from "@/components/ui/document-parts";
import { plural, sayCount, sayDuration } from "@/lib/values";
import { callsOf, failedAt, sayMissed } from "./runOnSteps";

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
          <h4 className="font-semibold">Request</h4>
          <TextBox label="Request"><code className="font-mono text-code">{pretty(call.arguments)}</code></TextBox>
          {call.arguments_truncated && <p className="text-xs text-muted-foreground">Only the first 2 KB are stored.</p>}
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

/** "3.2 s in 12 calls" */
export const sayTook = ({ calls = 0, duration_ms: ms = 0 }: StepRun) => (calls > 1 ? `${sayDuration(ms)} in ${plural(calls, "call")}` : sayDuration(ms));

/** Calls that failed and were sent again. */
const Again = ({ did: { failed_calls: n = 0, last_error: error } }: { did: StepRun }) => (n > 0 ? <p className="text-muted-foreground wrap-anywhere">{plural(n, "call")} failed{error ? `: “${error}”` : ""}. The run continued.</p> : null);

/** What a step did in the run that was opened. */
export function InRun({ step, run }: { step: string; run: RunFlow }) {
  const did = run.nodes[step];
  const failed = failedAt(run) === step;
  const calls = callsOf(step, run);
  return (
    <div className="mt-4 grid grid-cols-[minmax(0,1fr)] gap-2">
      <h3 className="font-semibold">In this run</h3>
      {!did?.reached && !failed && <p>{sayMissed(run, "this")}.</p>}
      {did && !failed && <Again did={did} />}
      {calls.length > 0 && <Calls calls={calls} />}
    </div>
  );
}
