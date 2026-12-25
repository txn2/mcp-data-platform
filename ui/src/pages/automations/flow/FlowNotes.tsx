import type { RunFlow } from "@/api/automations/flow";
import { useRunMore } from "@/api/automations/run";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { failedAt, isGoing, stepNow } from "./runOnSteps";

interface Props {
  one: One;
  run: RunFlow;
  numbers: ReadonlyMap<string, number>;
  onChoose: (step: string) => void;
  onLine: (line: number) => void;
}

const LONG = 300;
const LAST = /([^\n]+)\s*$/;
/** The message under the places in the code that led to it. */
const lastLine = (text = "") => {
  const said = LAST.exec(text)?.[1] ?? "";
  return said.length > LONG ? `${said.slice(0, LONG - 1)}…` : said;
};

/** The function and the line of a place between the steps. */
function betweenOf({ structure }: RunFlow["graph"], at: string | undefined) {
  const name = structure?.boxes?.find((b) => b.id === at)?.label?.split("(")[0];
  return { name, line: structure?.nodes.find((n) => n.id === at)?.line };
}

/** Where a run failed: a step, or a line between the steps, perhaps in a function. */
function placeOf({ run, numbers }: Props, known: number | undefined) {
  const at = failedAt(run);
  const no = at && numbers.get(at);
  if (no) return { step: at, where: ` at step ${sayCount(no)}` };
  const { name, line = known } = betweenOf(run.graph, at);
  return { line, where: `${name ? ` in the function “${name}”` : ""}${line ? ` at line ${sayCount(line)}` : ""}` };
}

function Failed(props: Props) {
  const { one, run, onChoose, onLine } = props;
  const failure = useRunMore(one.id, run.run_id, run.status).data?.failure;
  const { step, line, where } = placeOf(props, failure?.line);
  return (
    <Note tone="error" title={`The run failed${where}.`}>
      <span className="wrap-anywhere">{lastLine(run.error || failure?.message) || failure?.reason}</span>{" "}
      {step && <Button type="button" variant="link" className="px-0" onClick={() => onChoose(step)}>Show the step</Button>}
      {line && <Button type="button" variant="link" className="px-0" onClick={() => onLine(line)}>Show line {sayCount(line)}</Button>}
    </Note>
  );
}

/** What has to be known about the run before its steps are read. */
export function RunNote(props: Props) {
  const { run, one, numbers } = props;
  const older = run.version !== one.full.contract.version && <Note>It ran version {sayCount(run.version)}, so the steps of that version are shown.</Note>;
  const now = stepNow(run);
  if (run.cause === "refused") return <><Note tone="error" title="This run was refused before its first step.">{lastLine(run.error)}</Note>{older}</>;
  if (run.unplaced) return <><Note title="This run is too old to be shown on the steps.">At that time it was not recorded which step made which call.</Note>{older}</>;
  return (
    <>
      {run.status === "failed" && <Failed {...props} />}
      {isGoing(run) && <Note title="This run is not finished.">{now && numbers.has(now) && `It is at step ${sayCount(numbers.get(now)!)}.`}</Note>}
      {older}
    </>
  );
}

/** Calls that the drawing has no step for. */
export function OtherCalls({ run }: { run: RunFlow }) {
  const n = run.other_calls?.length ?? 0;
  if (n === 0 || run.unplaced) return null;
  const tools = [...new Set(run.other_calls!.map((c) => c.tool))];
  return <p className="text-muted-foreground wrap-anywhere">{plural(n, "call")} of the run {n === 1 ? "belongs" : "belong"} to no step, because the code chooses what to call while it runs: {tools.map((t, i) => <span key={t}>{i > 0 && ", "}<code className="font-mono text-code">{t}</code></span>)}.</p>;
}
