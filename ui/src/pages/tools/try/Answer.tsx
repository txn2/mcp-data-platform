import { useEffect, useRef, useState } from "react";
import { Ban, CircleCheck, Clock, Copy, Download, LoaderCircle, TriangleAlert, type LucideIcon } from "lucide-react";

import type { ToolAnswer, ToolPage } from "@/api/admin/hooks/tools";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { ShowAs } from "@/components/ui/document-parts";
import { JsonBlock } from "@/components/ui/json";
import { Note } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatTook } from "@/lib/chart";
import { copyText } from "@/lib/copyLink";
import { saveBlob } from "@/lib/download";
import { toolPath } from "@/lib/toolPath";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { callsPath } from "@/pages/dashboard/address";
import { hasValues, partsOf, tableOf, textsOf, toCsv, wholeText } from "./answerFile";
import { OtherParts, PlatformAdded, RowsOf } from "./AnswerParts";
import type { Run, RunEnd, Trying } from "./useTrying";

type Go = (path: string) => void;

const ENDS: Record<RunEnd, { word: string; icon: LucideIcon; tone: string }> = {
  worked: { word: "Worked", icon: CircleCheck, tone: "text-ok" },
  failed: { word: "Failed", icon: TriangleAlert, tone: "text-destructive" },
  refused: { word: "Not allowed", icon: Ban, tone: "text-destructive" },
  not_run: { word: "Did not run", icon: Ban, tone: "text-destructive" },
  held: { word: "Waits for approval", icon: Clock, tone: "text-warn" },
  lost: { word: "No answer", icon: TriangleAlert, tone: "text-destructive" },
  stopped: { word: "You stopped waiting", icon: Ban, tone: "" },
};

export function EndMark({ end }: { end: RunEnd }) {
  const { word, icon: Icon, tone } = ENDS[end];
  return <span className={`inline-flex items-center gap-1.5 font-medium ${tone}`}><Icon aria-hidden className="size-3.5" />{word}</span>;
}

const nameOf = (tool: ToolPage, persona: string) => tool.access.find((a) => a.persona === persona)?.name ?? persona;

/** Whether the server's own sentence about the rights is shown. A refusal names the persona itself. */
const saysRights = (run: Run) => run.end !== "refused" && Boolean(run.answer?.rights);

/** Whose rights a run had, where it is not said in the line below. A list names only a persona. */
function rightsOf(run: Run, tool: ToolPage, brief: boolean): string {
  if (!brief && saysRights(run)) return "";
  if (run.persona) return `with the rights of ${nameOf(tool, run.persona)}`;
  return brief ? "" : "with your own access";
}

/** "1.8 s · 1,000 rows · with the rights of Analyst" */
export function sayRun(run: Run, tool: ToolPage, brief = false): string {
  const rows = run.end === "worked" && run.answer?.rows !== undefined ? plural(run.answer.rows, "row") : "";
  return [run.took > 0 && run.end !== "not_run" && formatTook(run.took), rows, rightsOf(run, tool, brief)].filter(Boolean).join(" · ");
}

function Running({ since, changes }: { since: number; changes: boolean }) {
  const [s, setS] = useState(0);
  useEffect(() => {
    const tick = setInterval(() => setS(Math.round((Date.now() - since) / 1000)), 1000);
    return () => clearInterval(tick);
  }, [since]);
  return (
    <div className="grid gap-1.5">
      {/* Told once: a count that is read out every second would drown everything else. */}
      <p role="status" className="flex items-center gap-2 font-semibold"><LoaderCircle aria-hidden className="size-4 animate-spin motion-reduce:animate-none" />Running</p>
      {s > 0 && <p className="text-muted-foreground">For {plural(s, "second")}. It can take a few minutes.</p>}
      {s > 0 && changes && <p className="text-muted-foreground">If you stop waiting, the tool may still finish what it began.</p>}
    </div>
  );
}

function Failure({ run, tool, go }: { run: Run; tool: ToolPage; go: Go }) {
  const { message, hint } = run.answer ?? {};
  return (
    <>
      <p className="whitespace-pre-line wrap-anywhere">{message || textsOf(run.answer).join("\n\n") || "The tool did not say why."}</p>
      {hint && <p className="wrap-anywhere text-muted-foreground">{hint}</p>}
      {run.end === "refused" && <p><InnerLink to={toolPath(tool.name, "visibility")} go={go}>See the rules in Visibility</InnerLink></p>}
    </>
  );
}

const callsOf = (tool: ToolPage) => callsPath("1h", { tool: tool.name });

/** There is no answer: whether the tool ran is not known, unless it only reads. */
function NoAnswer({ run, tool, again, go }: { run: Run; tool: ToolPage; again: () => void; go: Go }) {
  const reads = tool.effect === "reads";
  const stopped = run.end === "stopped";
  const unsure = stopped ? "The tool may still have finished what it began. Look at its calls before you run it again." : "It is not known if the tool ran. Look at its calls before you run it again.";
  return (
    <>
      <p>{!stopped && "The connection to the server dropped before there was an answer. "}{reads ? (stopped ? "There is no answer." : "Try again.") : unsure}</p>
      <div className="flex flex-wrap items-center gap-3">
        {reads && <Button type="button" variant="outline" onClick={again}>Try again</Button>}
        {tool.counted && <InnerLink to={callsOf(tool)} go={go}>See its calls</InnerLink>}
      </div>
    </>
  );
}

function Held({ run, go }: { run: Run; go: Go }) {
  const id = run.answer?.approval_id;
  return (
    <>
      <p>A person has to approve this call before it runs. Nothing was changed.</p>
      {id && <Button type="button" variant="outline" className="justify-self-start" onClick={() => go(`/approvals/${encodeURIComponent(id)}`)}>See the request in the Inbox</Button>}
    </>
  );
}

function Cut({ limit }: { limit?: number }) {
  return <Note title="There are more rows.">The tool stops at the limit{limit !== undefined && `, ${plural(limit, "row")}`}. Set a higher limit if the tool has one, or ask for less.</Note>;
}

function Tools({ run, tool, raw, onRaw }: { run: Run; tool: ToolPage; raw: boolean; onRaw: (raw: boolean) => void }) {
  const table = tableOf(run.answer);
  const text = wholeText(run.answer);
  if (!text) return null;
  const save = () => {
    const [body, type, end] = table ? [toCsv(table), "text/csv", "csv"] : hasValues(run.answer) ? [text, "application/json", "json"] : [text, "text/plain", "txt"];
    saveBlob(new Blob([body], { type }), `${tool.name}.${end}`);
  };
  return (
    <div className="flex flex-wrap items-center gap-2">
      {table && <ShowAs label="How the answer is shown" value={raw ? "json" : "table"} onChange={(v) => onRaw(v === "json")} options={[{ value: "table", label: "Table" }, { value: "json", label: "JSON" }]} />}
      <Button type="button" variant="ghost" onClick={() => copyText(text, "The answer")}><Copy aria-hidden />Copy</Button>
      <Button type="button" variant="ghost" onClick={save}><Download aria-hidden />Download</Button>
    </div>
  );
}

/** The tool's own answer: rows as a table, other values as JSON, and texts as they are. */
function OwnAnswer({ answer, raw }: { answer: ToolAnswer; raw: boolean }) {
  const table = tableOf(answer);
  const texts = textsOf(answer);
  if (hasValues(answer)) return table && !raw ? <RowsOf table={table} /> : <JsonBlock title="Answer" value={answer.structured} />;
  return texts.map((t, i) => <CodeBlock key={i} title={texts.length > 1 ? `Text ${i + 1}` : "Text"} text={t} />);
}

function Worked({ run, answer, tool }: { run: Run; answer: ToolAnswer; tool: ToolPage }) {
  const [raw, setRaw] = useState(false);
  const others = partsOf(answer).filter((p) => p.type !== "text");
  if (!wholeText(answer) && others.length === 0) return <p>The tool ran and returned nothing.</p>;
  return (
    <>
      <Tools run={run} tool={tool} raw={raw} onRaw={setRaw} />
      {answer.cut && <Cut limit={answer.limit} />}
      <OwnAnswer key={run.id} answer={answer} raw={raw} />
      <OtherParts parts={others} />
      <PlatformAdded added={answer.added ?? []} />
    </>
  );
}

function Outcome({ run, trying, tool, go }: { run: Run; trying: Trying; tool: ToolPage; go: Go }) {
  switch (run.end) {
    case "worked": return <Worked run={run} answer={run.answer!} tool={tool} />;
    case "failed":
    case "refused": return <Failure run={run} tool={tool} go={go} />;
    case "not_run": return <p className="wrap-anywhere">{run.why}</p>;
    case "held": return <Held run={run} go={go} />;
    default: return <NoAnswer run={run} tool={tool} again={() => void trying.run(run)} go={go} />;
  }
}

function Ended({ run, trying, tool, go }: { run: Run; trying: Trying; tool: ToolPage; go: Go }) {
  return (
    <>
      <p className="flex flex-wrap items-center gap-x-3 gap-y-1"><EndMark end={run.end} /><span className="text-muted-foreground">{sayRun(run, tool)}</span></p>
      {saysRights(run) && <p className="text-muted-foreground wrap-anywhere">{run.answer?.rights}</p>}
      {!trying.same && <p className="text-muted-foreground">The values on this page are not the ones of this run.</p>}
      <Outcome run={run} trying={trying} tool={tool} go={go} />
    </>
  );
}

/** What came back, or that it is still running. It takes the cursor when either changes, so the answer is read next. */
export function Answer({ tool, trying, go }: { tool: ToolPage; trying: Trying; go: Go }) {
  const { running, shown } = trying;
  const phone = useIsMobile();
  const box = useRef<HTMLDivElement>(null);
  const now = running ? `running ${running.since}` : shown ? `run ${shown.id}` : "";
  const last = useRef(now);
  useEffect(() => {
    if (last.current === now) return;
    last.current = now;
    if (!now) return;
    box.current?.focus({ preventScroll: true });
    // On a phone it stands under a long form.
    box.current?.scrollIntoView({ block: phone ? "start" : "nearest" });
  }, [now, phone]);
  return (
    <div ref={box} tabIndex={-1} role="region" aria-label="Answer" className="scroll-mt-4 max-md:scroll-mt-20 rounded-md outline-none">
      <SectionCard title="Answer">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
          {running ? <Running since={running.since} changes={tool.effect !== "reads"} /> : shown ? <Ended run={shown} trying={trying} tool={tool} go={go} /> : <p className="text-muted-foreground">The answer appears here after you press “Run”.</p>}
        </div>
      </SectionCard>
    </div>
  );
}
