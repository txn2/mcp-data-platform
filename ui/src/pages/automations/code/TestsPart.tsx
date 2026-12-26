import { useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleCheck, CircleX, ClipboardList } from "lucide-react";

import { ranOf, runTests, useTests, type TestResults } from "@/api/automations/code";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { LoadingRows, Note, NotLoaded, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { Few } from "../parts/Few";
import { useParams } from "../parts/useParams";
import { toAutomation } from "../routes";
import { whyNot } from "../words";
import { readCode } from "./draft";
import { sayLine } from "./Refusals";

type Test = NonNullable<TestResults["tests"]>[number];

const FIRST = 12;
const PLACES = 8;

/** The code as it stands in Source, saved or not. */
const textOf = ({ id, writes, full }: One) => (writes && readCode(id)?.text) || full.source;

/** The tests that were run from here, with the code as it was then. */
function useRan(one: One, text: string, now: boolean) {
  const qc = useQueryClient();
  const { id, full } = one;
  const [ran, setRan] = useState<string | null>(() => (now || qc.getQueryData(ranOf(id, text)) ? text : null));
  const asked = useQuery({
    queryKey: ranOf(id, ran ?? ""),
    queryFn: () => runTests(id, ran === full.source ? undefined : ran!),
    enabled: ran !== null,
    staleTime: Infinity,
    retry: false,
  });
  const run = () => {
    if (ran === text) void asked.refetch();
    else setRan(text);
  };
  return { ran, run, busy: ran !== null && asked.isFetching, data: ran === null ? undefined : asked.data, error: ran === null ? null : asked.error };
}

function sayPassed({ passed, failed }: TestResults): string {
  const all = passed + failed;
  if (failed > 0) return `${sayCount(failed)} of ${sayCount(all)} ${all === 1 ? "test" : "tests"} failed`;
  if (all === 1) return "The test passed";
  return all === 2 ? "Both tests passed" : `All ${sayCount(all)} tests passed`;
}

/** How much of the code the tests run, with a mark at what a save needs. */
function Tested({ percent, needed }: Pick<TestResults, "percent" | "needed">) {
  const low = percent < needed;
  return (
    <div className="grid gap-1.5">
      <p className="flex flex-wrap items-baseline gap-x-3"><b className="font-semibold">{percent}% of the code is tested</b><span className="text-xs text-muted-foreground">{low ? "Too little to save. " : ""}{needed}% is needed to save</span></p>
      <div aria-hidden className="relative h-2 rounded-full bg-muted">
        <div className={cn("h-full rounded-full", low ? "bg-destructive" : "bg-ok")} style={{ width: `${percent}%` }} />
        <span className="absolute -inset-y-0.5 w-0.5 bg-foreground" style={{ left: `${needed}%` }} />
      </div>
    </div>
  );
}

function Summary({ results, when, action }: { results: TestResults; when: ReactNode; action: ReactNode }) {
  const bad = results.failed > 0;
  const Icon = bad ? CircleX : CircleCheck;
  return (
    <section aria-label="Result of the tests" className={cn("grid gap-3 rounded-lg border bg-card p-3", bad ? "border-destructive" : "border-ok")}>
      <div className="flex flex-wrap items-start gap-2">
        <Icon aria-hidden className={cn("mt-1 size-4.5 shrink-0", bad ? "text-destructive" : "text-ok")} />
        <div className="min-w-0 flex-1">
          <h3 className="text-base font-semibold" aria-live="polite">{sayPassed(results)}</h3>
          <p className="text-xs text-muted-foreground">{when}</p>
        </div>
        {action}
      </div>
      <Tested {...results} />
    </section>
  );
}

function LineButton({ test: { name, passed }, line, onLine }: { test: Test; line: number; onLine: (line: number) => void }) {
  const says = passed ? "Line" : "Go to line";
  return <Button type="button" variant={passed ? "link" : "outline"} aria-label={`${says} ${line}, of the test ${name}`} onClick={() => onLine(line)}>{says} {sayCount(line)}</Button>;
}

const sayState = ({ passed, not_run }: Test) => (passed ? "Passed: " : not_run ? "Not run: " : "Failed: ");

function OneTest({ test, onLine }: { test: Test; onLine: (line: number) => void }) {
  const { name, text, passed, failure, line } = test;
  const Icon = passed ? CircleCheck : CircleX;
  return (
    <li className="flex items-start gap-2 border-t py-2.5 first:border-t-0">
      <Icon aria-hidden className={cn("mt-0.5 size-4 shrink-0", passed ? "text-ok" : "text-destructive")} />
      <div className="min-w-0 flex-1">
        <span className="sr-only">{sayState(test)}</span>
        <b className="font-medium wrap-anywhere">{text || name}</b>
        {text && <p><code className="font-mono text-xs text-muted-foreground wrap-anywhere">{name}</code></p>}
        {failure && <p className="mt-1 whitespace-pre-wrap text-destructive wrap-anywhere">{failure}</p>}
      </div>
      {line && <LineButton test={test} line={line} onLine={onLine} />}
    </li>
  );
}

function List({ tests, onLine }: { tests: Test[]; onLine: (line: number) => void }) {
  const sorted = [...tests].sort((a, b) => Number(a.passed) - Number(b.passed));
  return <DocumentCard title="Tests"><Few items={sorted} most={FIRST}>{(shown) => <ul>{shown.map((t) => <OneTest key={t.name} test={t} onLine={onLine} />)}</ul>}</Few></DocumentCard>;
}

function Untested({ results: { untested = [], untested_lines: lines = untested.length }, onLine }: { results: TestResults; onLine: (line: number) => void }) {
  if (untested.length === 0) return <DocumentCard title="Every line is tested"><p className="text-muted-foreground">Each line of the code is run by at least one test. This does not prove that every case is tested.</p></DocumentCard>;
  return (
    <DocumentCard title={lines === 1 ? "1 line is not tested" : `${sayCount(lines)} lines are not tested`}>
      <Few items={untested} most={PLACES}>
        {(shown) => (
          <ul>
            {shown.map((u) => (
              <li key={u.from} className="border-t py-2 first:border-t-0">
                <Button type="button" variant="link" className="px-0" onClick={() => onLine(u.from)}>{sayLine(u.from, u.to)}</Button>
                {u.code && <p><code className="font-mono text-code wrap-anywhere">{u.code}</code></p>}
              </li>
            ))}
          </ul>
        )}
      </Few>
    </DocumentCard>
  );
}

interface Shows {
  one: One;
  dirty: boolean;
  /** They were run from here with other code than there is now. */
  old: boolean;
  mine: boolean;
}

const Run = ({ onRun, children, first }: { onRun: () => void; children: ReactNode; first?: boolean }) => <Button type="button" variant={first ? "default" : "outline"} onClick={onRun}>{children}</Button>;

/** Whether what is shown belongs to the code as it is now. */
function Stale({ shows: { one, dirty, old, mine }, onRun }: { shows: Shows; onRun: () => void }) {
  if (old) return <Note tone="warn" title="You changed the code after these tests."><Run onRun={onRun}>{dirty ? "Run the tests with my changes" : "Run the tests"}</Run></Note>;
  if (!dirty || mine) return null;
  return <Note title={`These results are for version ${sayCount(one.full.contract.version)}.`}><p className="mb-2">Your changes are not in them.</p><Run onRun={onRun}>Run the tests with my changes</Run></Note>;
}

function sayWhen({ one, mine, old, dirty }: Shows, results: TestResults, ran: boolean): ReactNode {
  if (ran) return old ? "Just now, before your last changes" : mine && dirty ? "Just now, with your changes" : `Just now, version ${sayCount(one.full.contract.version)}`;
  return <>When version {sayCount(results.version)} was saved{results.saved_at && <>, <When at={results.saved_at} /></>}</>;
}

/** No results: they were not kept, there are no tests, or they did not run. */
function None({ one, results, onRun }: { one: One; results: TestResults; onRun: () => void }) {
  const { writes, open, full } = one;
  const version = sayCount(full.contract.version);
  if (results.not_run) return <Say error icon={CircleX} title="The tests did not run" actions={writes && <><Run first onRun={onRun}>Run the tests</Run><Button type="button" variant="outline" onClick={() => open("source")}>Go to Source</Button></>}>{results.not_run}</Say>;
  if (!results.kept) return <Say icon={ClipboardList} title={`No test results for version ${version}`} actions={writes && <Run first onRun={onRun}>Run the tests</Run>}>Version {version} was saved before results were kept. {writes ? "Run the tests to see if they pass." : "The owner can run the tests."}</Say>;
  if (!writes) return <Say icon={ClipboardList} title="No tests yet">This version has no tests.</Say>;
  return (
    <Say icon={ClipboardList} title="No tests yet" actions={<Button type="button" onClick={() => open("source")}>Go to Source</Button>}>
      A test shows that the automation still works after a change. The next version needs at least one. To make one, press “Try…” in Source, then copy the lines for a test from the result.
    </Say>
  );
}

function Found({ shows, results, ran, onRun }: { shows: Shows; results: TestResults; ran: boolean; onRun: () => void }) {
  const { id, base, writes, go } = shows.one;
  const { tests = [] } = results;
  if (tests.length === 0 || results.not_run) return <None one={shows.one} results={results} onRun={onRun} />;
  const onLine = (line: number) => go(`${toAutomation(id, "source", base)}?line=${line}`);
  return (
    <>
      <Summary results={results} when={sayWhen(shows, results, ran)} action={writes && <Run onRun={onRun}>Run the tests</Run>} />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <List tests={tests} onLine={onLine} />
        <Untested results={results} onLine={onLine} />
      </div>
    </>
  );
}

const Waiting = ({ running }: { running: boolean }) => <DocumentCard title="Tests">{running && <p role="status" className="mb-2">The tests are running…</p>}<LoadingRows rows={4} /></DocumentCard>;

const NoneYet = ({ asked }: { asked: ReturnType<typeof useTests> }) =>
  asked.isError ? <NotLoaded what="The tests" still="The automation is not affected." onRetry={() => void asked.refetch()} /> : <Waiting running={false} />;

/** What the tests found, what they do not reach, and running them again (#3406). */
export function TestsPart({ one }: { one: One }) {
  const { id, writes, full } = one;
  const { get } = useParams(one.currentPath, one.go);
  const text = textOf(one);
  const saved = useTests(id);
  const { ran, run, busy, data, error } = useRan(one, text, writes && get("mine") === "1");
  const results = data ?? saved.data;
  if (busy) return <Waiting running />;
  if (!results) return <NoneYet asked={saved} />;
  const here = data !== undefined;
  const shows: Shows = { one, dirty: text !== full.source, mine: here && ran === text, old: here && ran !== text };
  return (
    <>
      {error && <Note tone="error" title="The tests did not run">{whyNot(error)}</Note>}
      <Stale shows={shows} onRun={run} />
      <Found shows={shows} results={results} ran={here} onRun={run} />
    </>
  );
}
