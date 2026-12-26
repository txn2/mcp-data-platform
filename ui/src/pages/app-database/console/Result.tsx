import { useState } from "react";
import { CircleCheck, Copy, Download } from "lucide-react";

import type { Answered, Ran } from "@/api/appdb/console";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { Loading, Note } from "@/components/ui/say";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useCopy } from "@/lib/useCopy";
import { plural, sayCount } from "@/lib/values";
import { spell } from "../words";
import { asTabs, saveCsv } from "./csv";
import { sayValue, splitSql } from "./sql";

const FIRST = 50;
const MORE = 200;
const LONG = 120;

/** What was sent, and what came back of it. */
export interface Outcome {
  sql: string;
  readOnly: boolean;
  answer?: Ran;
  /** The server refused to run it, or no answer came. */
  error?: { status?: number; message?: string };
}

const Says = ({ children }: { children: string }) => <pre className="max-h-60 overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere">{children}</pre>;

const isLong = (value: unknown) => value !== null && sayValue(value).length > LONG;

function Value({ value, whole }: { value: unknown; whole: boolean }) {
  if (value === null || value === undefined) return <span className="text-muted-foreground">empty (NULL)</span>;
  const text = sayValue(value);
  return <>{whole || text.length <= LONG ? text : `${text.slice(0, LONG)}…`}</>;
}

function Rows({ answer, at }: { answer: Answered; at: number }) {
  const [shown, setShown] = useState(FIRST);
  const [whole, setWhole] = useState(false);
  const rows = answer.rows ?? [];
  const visible = rows.slice(0, shown);
  return (
    <>
      <div data-grid role="region" aria-label={`Rows of result ${at}`} tabIndex={0} className="max-h-120 overflow-auto rounded-md border focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">
        <Table>
          <TableHeader><TableRow>{(answer.columns ?? []).map((c, i) => <TableHead key={i} title={c.type} className="whitespace-nowrap">{c.name}</TableHead>)}</TableRow></TableHeader>
          <TableBody>{visible.map((row, r) => <TableRow key={r}>{row.map((value, i) => <TableCell key={i} className="max-w-120 align-top font-mono text-code whitespace-pre-wrap"><Value value={value} whole={whole} /></TableCell>)}</TableRow>)}</TableBody>
        </Table>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {rows.length > shown && <><Button variant="link" className="-ml-1 px-1" onClick={() => setShown(shown + MORE)}>Show {sayCount(Math.min(MORE, rows.length - shown))} more</Button><span className="text-xs text-muted-foreground">{sayCount(shown)} of {sayCount(rows.length)}</span></>}
        {visible.some((row) => row.some(isLong)) && <Button variant="link" className="-ml-1 px-1" onClick={() => setWhole(!whole)}>{whole ? "Shorten long values" : "Show full values"}</Button>}
      </div>
    </>
  );
}

const DID: Record<string, string> = { INSERT: "added", UPDATE: "changed", DELETE: "deleted", MERGE: "changed" };

function titleOf({ rows, columns, command, rows_affected: affected, truncated }: Answered, undone: boolean): string {
  const did = DID[command.split(" ")[0]!.toUpperCase()];
  if (did) return `${plural(affected, "row")} ${did}${undone ? ", rolled back" : ""}`;
  if (!columns?.length) return undone ? "Completed, rolled back" : "Completed";
  const count = rows?.length ?? 0;
  return truncated ? `The first ${sayCount(count)} rows` : plural(count, "row");
}

function ResultTools({ answer, at, name }: { answer: Answered; at: number; name: string }) {
  const { copied, copy } = useCopy();
  return (
    <span className="flex flex-wrap items-center gap-1">
      {copied === "no" && <span role="status">Copying failed. Download the rows instead.</span>}
      <Button variant="ghost" size="sm" done={copied === "yes" && "Copied"} aria-label={copied === "yes" ? "Copied" : `Copy the rows of result ${at}`} onClick={() => copy(asTabs(answer))}><Copy aria-hidden />Copy</Button>
      <Button variant="ghost" size="sm" aria-label={`Download result ${at} as a CSV file`} onClick={() => saveCsv(answer, `${name}-${at}.csv`)}><Download aria-hidden />Download</Button>
    </span>
  );
}

function OneResult({ answer, sql, at, several, undone, name }: { answer: Answered; sql?: string; at: number; several: boolean; undone: boolean; name: string }) {
  const any = (answer.rows?.length ?? 0) > 0;
  return (
    <li className="grid min-w-0 gap-2 border-b py-3 first:pt-0 last:border-b-0 last:pb-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-semibold">{several && `${at}. `}{titleOf(answer, undone)}</h3>
        {any && <ResultTools answer={answer} at={at} name={name} />}
      </div>
      {several && sql && <code className="line-clamp-2 text-code wrap-anywhere text-muted-foreground">{sql}</code>}
      {answer.truncated && <p className="text-xs text-muted-foreground">More rows are available. Use LIMIT and WHERE to narrow the query, or increase the maximum rows in the settings of the connection.</p>}
      {any && <Rows answer={answer} at={at} />}
    </li>
  );
}

/** What became of the data when a query failed. */
function sayFailed({ readOnly, answer }: Outcome, count: number): string {
  if (readOnly) return /read-only transaction/i.test(answer?.error?.detail ?? "") ? "The query would change data, and “Read-only” is on." : "";
  return count > 1 ? "No changes were saved, including those of the previous queries." : "No changes were saved.";
}

function Failed({ outcome, queries }: { outcome: Outcome; queries: string[] }) {
  const { index, summary, detail } = outcome.answer!.error!;
  const several = queries.length > 1;
  // Past the last query it was the saving at the end that failed.
  const saving = index >= queries.length;
  const title = saving ? "The changes could not be saved." : several ? `Query ${index + 1} of ${queries.length} failed.` : "The query failed.";
  return (
    <>
      <Note tone="error" title={title}>{sayFailed(outcome, queries.length)}</Note>
      <Says>{detail || summary}</Says>
      {several && !saving && <code className="line-clamp-3 text-code wrap-anywhere text-muted-foreground">{queries[index]}</code>}
    </>
  );
}

/** No answer is not the same as a refusal: then it is not known what ran. */
function Unanswered({ outcome: { error, readOnly } }: { outcome: Outcome }) {
  const refused = error?.status !== undefined && error.status >= 400 && error.status < 500;
  if (refused) return <Note tone="error" title="The query could not be run.">{error.message}</Note>;
  return (
    <Note tone="error" title="It is not known whether the query ran.">
      The connection was lost before a response arrived. {readOnly ? "The query is read-only, so you can run it again." : "Check the data before you run it again."}
    </Note>
  );
}

function Running({ longest }: { longest?: number }) {
  return (
    <>
      <p role="status" className="font-semibold">Running</p>
      {longest !== undefined && <p className="text-xs text-muted-foreground">Queries are stopped after {spell(longest)}.</p>}
      <Loading label="Running the queries" usual="The query timeout is set on the connection." />
    </>
  );
}

const Saved = ({ name }: { name: string }) => (
  <div role="status">
    <p className="flex items-center gap-1.5 font-semibold"><CircleCheck aria-hidden className="size-4.5 text-ok" />Changes saved in {name}</p>
    <p className="text-muted-foreground">“Read-only” is on again.</p>
  </div>
);

function Answer({ outcome, answer, name }: { outcome: Outcome; answer: Ran; name: string }) {
  const queries = splitSql(outcome.sql);
  const results = answer.results ?? [];
  const undone = answer.error !== undefined && !outcome.readOnly;
  return (
    <>
      {answer.error && <Failed outcome={outcome} queries={queries} />}
      {answer.committed && <Saved name={name} />}
      {results.length > 0 && <ul aria-label="Results">{results.map((r) => <OneResult key={r.index} answer={r} at={r.index + 1} sql={queries[r.index]} several={queries.length > 1} undone={undone} name={name} />)}</ul>}
    </>
  );
}

/** What came back of the last run. */
export function ResultCard({ outcome, running, longest, name }: { outcome?: Outcome; running: boolean; /** Seconds. */ longest?: number; name: string }) {
  if (running) return <Part title="Result"><Running longest={longest} /></Part>;
  if (!outcome) return null;
  return <Part title="Result">{outcome.answer ? <Answer outcome={outcome} answer={outcome.answer} name={name} /> : <Unanswered outcome={outcome} />}</Part>;
}
