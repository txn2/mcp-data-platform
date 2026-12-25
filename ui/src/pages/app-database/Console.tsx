import { useRef, useState, type KeyboardEvent } from "react";
import { Columns3, History, Play, Table2 } from "lucide-react";

import { useConnectionSettings, type ConnectionSettings } from "@/api/admin/hooks/connectionPage";
import { findNames, useRunSql, type SqlName } from "@/api/appdb/console";
import { Part } from "./Part";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { Fact, Facts } from "@/components/ui/values";
import type { PickItem, PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { sayCount, sayWhen } from "@/lib/values";
import { pageOf } from "@/pages/connections/words";
import { Loaded } from "@/pages/connections/parts";
import type { DatabaseProps } from "./Health";
import { ResultCard, type Outcome } from "./console/Result";
import { RunQuestion } from "./console/RunQuestion";
import { putIn, splitSql, sqlProblem } from "./console/sql";
import { useVisit } from "./console/visit";
import { spell } from "./words";

/** The limits that the server says a connection has, its own or the standard. */
type Limited = ConnectionSettings & {
  statement_timeout_seconds?: number;
  statement_timeout_source?: string;
  max_rows?: number;
  max_rows_source?: string;
};

const from = (source?: string) => (source === "connection" ? " (set on this connection)" : " (standard)");

function LimitsCard({ connection, onSettings }: Pick<DatabaseProps, "connection"> & { onSettings: () => void }) {
  const settings = useConnectionSettings(connection);
  return (
    <Part title="Limits">
      <Loaded from={settings} what="The limits">
        {(read) => {
          const { statement_timeout_seconds: seconds, statement_timeout_source: whose, max_rows: rows, max_rows_source: rowsWhose } = read as Limited;
          return (
            <Facts className="[&>div]:block">
              <Fact label="Longest query">{seconds === undefined ? "Not known" : `${spell(seconds)}${from(whose)}`}</Fact>
              <Fact label="Most rows in one result">{rows === undefined ? "Not known" : `${sayCount(rows)}${from(rowsWhose)}`}</Fact>
            </Facts>
          );
        }}
      </Loaded>
      <p className="text-xs text-muted-foreground">They hold here and for automations. An automation can set a shorter time for a query, but not a longer one.</p>
      <div><Button variant="link" className="-ml-1 px-1" onClick={onSettings}>Change them in the settings</Button></div>
    </Part>
  );
}

const itemOf = ({ schema, table, column, type, text }: SqlName): PickItem => {
  const place = schema === "public" ? table : `${schema}.${table}`;
  return column
    ? { id: `${place}.${column}/${text}`, name: column, detail: `Column of ${place}${type ? `, ${type}` : ""}`, group: "Columns", icon: Columns3 }
    : { id: `${place}/${text}`, name: place, group: "Tables", icon: Table2 };
};

/** The names by their row in the picker, which hands back the row and not what goes into the query. */
const textIn = (id: string) => id.slice(id.indexOf("/") + 1);

const names = (name: string): PickSource => ({
  word: ["name", "names"], placeholder: "Search tables and columns", whenEmpty: "The database has no tables yet.",
  search: async (text, signal) => {
    const { items } = await findNames(name, text, signal);
    return { items: (items ?? []).map(itemOf) };
  },
});

/** The text, where the cursor stands in it, and what goes into it. */
function useEditor(name: string) {
  const visit = useVisit(name);
  const box = useRef<HTMLDivElement>(null);
  const at = useRef<number>(undefined);
  const put = (text: string) => {
    visit.setText(text);
    at.current = undefined;
    // The picker closes first, which gives its own box the cursor.
    requestAnimationFrame(() => box.current?.querySelector("textarea")?.focus());
  };
  return { visit, box, at, put };
}

/** Runs one text at a time. A run that changed something turns "Read only" on again. */
function useRunning(name: string, keep: (sql: string, readOnly: boolean) => void) {
  const run = useRunSql(name);
  const [readOnly, setReadOnly] = useState(true);
  const [outcome, setOutcome] = useState<Outcome>();
  const result = useRef<HTMLDivElement>(null);
  const start = (sql: string) => {
    if (run.isPending) return;
    setOutcome(undefined);
    requestAnimationFrame(() => result.current?.scrollIntoView({ block: "nearest" }));
    keep(sql, readOnly);
    run.mutateAsync({ sql, read_only: readOnly }).then(
      (answer) => {
        setOutcome({ sql, readOnly, answer });
        if (answer.committed) setReadOnly(true);
        if (!result.current) toast({ text: answer.error ? "The query failed." : "The query is done." });
      },
      (error: Outcome["error"]) => setOutcome({ sql, readOnly, error }),
    ).finally(() => result.current?.scrollIntoView({ block: "nearest" }));
  };
  return { start, running: run.isPending, outcome, readOnly, setReadOnly, result };
}

interface EditorProps {
  name: string;
  editor: ReturnType<typeof useEditor>;
  /** What is wrong with the text, once somebody tried to run it. */
  problem?: string;
  onText: (text: string) => void;
  onRun: () => void;
}

/** The SQL, and what can be put into it. */
function Editor({ name, editor: { visit, box, at, put }, problem, onText, onRun }: EditorProps) {
  const onKey = (e: KeyboardEvent) => {
    if (e.key !== "Enter" || !(e.metaKey || e.ctrlKey)) return;
    e.preventDefault();
    onRun();
  };
  return (
    <>
      <div ref={box} onKeyDown={onKey} onSelect={(e) => { at.current = (e.target as HTMLTextAreaElement).selectionStart; }}>
        <TextAreaField
          label="SQL"
          required
          code
          rows={7}
          value={visit.text}
          onChange={onText}
          missing="Write a query."
          check={sqlProblem}
          error={problem}
          help="Several queries are separated by a semicolon. They run together: if one fails, nothing is saved. Up to 1 MB."
        />
      </div>
      <div className="grid items-start gap-3 sm:grid-cols-2">
        <PickOneField label="Put in a table or column" empty="Choose a name" source={names(name)} value={null} onChange={(id) => id && put(putIn(visit.text, textIn(id), at.current))} />
        {visit.ran.length > 0 && (
          <PickOneField
            label="Use one that you ran before"
            empty="Choose a query"
            source={{ word: ["query", "queries"], placeholder: "Search what you ran", items: visit.ran.map((r, i) => ({ id: String(i), name: r.sql.replace(/\s+/g, " ").slice(0, 90), detail: `${r.readOnly ? "Read only" : "Changes were allowed"}, ${sayWhen(new Date(r.at))}`, icon: History })) }}
            value={null}
            onChange={(id) => id && put(visit.ran[Number(id)]!.sql)}
          />
        )}
      </div>
    </>
  );
}

const problemOf = (sql: string) => sqlProblem(sql) || (splitSql(sql).length === 0 ? "Write a query." : "");

function RunLine({ running, onRun }: { running: boolean; onRun: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-3">
      <Button onClick={onRun} disabled={running}><Play aria-hidden />{running ? "Running" : "Run"}</Button>
      <span className="min-w-0 flex-1 basis-60 text-xs text-muted-foreground">The portal keeps the text of the SQL in its record of events, with the values in it.</span>
    </div>
  );
}

/** Runs SQL in the real database. It only reads until somebody allows more, and then it asks (#3469). */
export function Console({ connection, go }: DatabaseProps) {
  const { name } = connection;
  const editor = useEditor(name);
  const { visit, box } = editor;
  const { start, running, outcome, readOnly, setReadOnly, result } = useRunning(name, visit.keep);
  const [asking, setAsking] = useState(false);
  const [tried, setTried] = useState(false);
  const settings = useConnectionSettings(connection).data as Limited | undefined;
  const locked = settings?.config.read_only === true;
  const reads = locked || readOnly;
  const problem = problemOf(visit.text);
  const onRun = () => {
    if (running) return;
    setTried(true);
    if (problem) box.current?.querySelector("textarea")?.focus();
    else if (reads) start(visit.text);
    else setAsking(true);
  };
  const limits = <LimitsCard connection={connection} onSettings={() => go(pageOf(connection, "settings"))} />;
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
      <Part
        title="Query"
        className={reads ? undefined : "border-warn"}
        action={<SwitchField label="Read only" value={reads} onChange={setReadOnly} reason={locked ? "This connection is read only. That is set in its settings." : undefined} />}
      >
        {!reads && <Note tone="warn" title="Changes are saved in the real database.">The applications that use it see them at once. There is no undo.</Note>}
        <Editor name={name} editor={editor} problem={tried ? problem : undefined} onText={(text) => { setTried(false); visit.setText(text); }} onRun={onRun} />
        <RunLine running={running} onRun={onRun} />
      </Part>
      <div className="max-lg:order-last">{limits}</div>
      <div ref={result} className="scroll-my-4 empty:hidden lg:col-span-2"><ResultCard outcome={outcome} running={running} longest={settings?.statement_timeout_seconds} name={name} /></div>
      {asking && <RunQuestion sql={visit.text} name={name} onClose={() => setAsking(false)} onRun={() => start(visit.text)} />}
    </div>
  );
}
