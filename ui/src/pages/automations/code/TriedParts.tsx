import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import type { FunctionWork, Tried, TriedOutput } from "@/api/automations/code";
import { Button } from "@/components/ui/button";
import { TextBox, useCopyText } from "@/components/ui/document-parts";
import { JsonBlock } from "@/components/ui/json";
import { formatBytes } from "@/lib/format";
import { plural, sayCount, sayDuration } from "@/lib/values";
import { byName, compareNames } from "@/lib/sortByName";
import { Few } from "../parts/Few";

// What a try did: how long it took, its files, what it printed, and the lines for a test.

const FORMATS: Record<string, string> = { csv: "CSV", json: "JSON", html: "Web page", md: "Text", markdown: "Text", parquet: "Parquet", xlsx: "Excel", pdf: "PDF" };

const factsOf = (o: TriedOutput) =>
  [FORMATS[o.format ?? ""] ?? o.format, o.row_count !== undefined && !o.document && plural(o.row_count, "row"), o.bytes !== undefined && formatBytes(o.bytes)].filter(Boolean).join(", ");

function Files({ files }: { files: TriedOutput[] }) {
  return (
    <Few items={files}>
      {(shown) => (
        <ul>
          {shown.map((o) => (
            <li key={`${o.name}:${o.destination}`} className="border-t py-2 first:border-t-0 wrap-anywhere">
              <b className="font-medium">{o.name}</b>
              <p className="text-xs text-muted-foreground">{factsOf(o)}. {o.written ? "It was written." : "It was not written."}</p>
              {o.table && <p className="text-xs text-muted-foreground">Table {o.table}</p>}
            </li>
          ))}
        </ul>
      )}
    </Few>
  );
}

const bySteps = (a: FunctionWork, b: FunctionWork) => b.steps - a.steps || compareNames(a.function, b.function);

function Work({ list }: { list: FunctionWork[] }) {
  const [open, setOpen] = useState(false);
  const Icon = open ? ChevronDown : ChevronRight;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={open} onClick={() => setOpen(!open)}><Icon aria-hidden />Which function did the most work</Button>
      {open && (
        <ul className="rounded-md border">
          {[...list].sort(bySteps).map((f) => (
            <li key={`${f.file}:${f.line}:${f.function}`} className="border-t px-3 py-2 first:border-t-0">
              <code className="font-mono text-code wrap-anywhere">{f.function}</code>
              <p className="text-xs text-muted-foreground">{plural(f.calls, "call")}, {plural(f.steps, "step")}</p>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

const linesFor = (recording: string, files: boolean) => `
def test_new():
    """Say what must be true."""
    testing.replay("${recording}")
    main()
    assert.eq(${files ? "testing.outputs().exports[0].rows[0]" : "testing.outputs().result"}, {})
`;

/** The answers of the try, to compare with in a test. */
function ForTest({ recording, files }: { recording: string; files: boolean }) {
  const { button, refused } = useCopyText(linesFor(recording, files), "The lines for a test", "Copy the lines for a test");
  return (
    <section className="grid justify-items-start gap-1.5">
      <h4 className="font-semibold">Make a test of it</h4>
      <p>This try is recorded. A test can use the recorded answers. Paste the lines at the end of the code.</p>
      {button}
      {refused}
    </section>
  );
}

const Fact = ({ name, children }: { name: string; children: React.ReactNode }) => <><dt className="text-muted-foreground">{name}</dt><dd className="min-w-0 wrap-anywhere">{children}</dd></>;

function Memory({ state, writes }: { state: Record<string, unknown>; writes: boolean }) {
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <p>{writes ? "The memory was not changed. " : ""}A normal run would remember this for the next run:</p>
      <JsonBlock title="For the next run" value={state} />
    </section>
  );
}

function Changed({ tried: { writes = [], writes_total: total = 0 } }: { tried: Tried }) {
  if (writes.length === 0) return null;
  return (
    <section>
      <h4 className="font-semibold">What it changed</h4>
      <ul className="list-disc pl-5 wrap-anywhere">{[...writes].sort(byName((w) => w.call)).map((w) => <li key={`${w.call}:${w.tool}`}>{plural(w.count, "time")} with <code className="font-mono text-code">{w.tool ?? w.call}</code></li>)}</ul>
      {total > writes.reduce((n, w) => n + w.count, 0) && <p>{plural(total, "change")} in all.</p>}
    </section>
  );
}

function Printed({ tried: { log, log_truncated: cut } }: { tried: Tried }) {
  if (!log) return null;
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <h4 className="font-semibold">Printed text</h4>
      <TextBox label="Printed text"><code className="font-mono text-code">{log}</code></TextBox>
      {cut && <p className="text-xs text-muted-foreground">Only the first 64 KB are kept.</p>}
    </section>
  );
}

function Measured({ tried: { metrics = {}, environment } }: { tried: Tried }) {
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1">
      <Fact name="It took">{sayDuration(metrics.duration_ms ?? 0)}</Fact>
      <Fact name="Queries">{sayCount(metrics.queries ?? 0)}</Fact>
      {environment && <Fact name="Environment">{environment}</Fact>}
    </dl>
  );
}

/** All that is known about a try, below what became of it. */
export function TriedParts({ tried, writes }: { tried: Tried; writes: boolean }) {
  const { outputs = [], state, steps_by_function: work = [], recording } = tried;
  const files = outputs.length > 0;
  return (
    <>
      <Measured tried={tried} />
      <Changed tried={tried} />
      {files && <section><h4 className="font-semibold">Files</h4><Files files={outputs} /></section>}
      {state && <Memory state={state} writes={writes} />}
      <Printed tried={tried} />
      {work.length > 1 && <Work list={work} />}
      {recording && <ForTest recording={recording} files={files} />}
    </>
  );
}
