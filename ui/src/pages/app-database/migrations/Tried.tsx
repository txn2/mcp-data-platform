import type { Migration, Tried as Answer } from "@/api/appdb/migrations";
import { migrationRefusal } from "@/api/migrationFailure";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { listed, said } from "../words";
import { sayWorked, triedTables, type TriedTable } from "./story";

const Sql = ({ label, children }: { label: string; children: string }) => (
  <pre role="region" aria-label={label} tabIndex={0} className="max-h-60 overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{children}</pre>
);

const order = (at: number, of: number) => (of > 1 ? `It is statement ${at} of ${of}` : "It is its only statement");

/** What the database said of the migration it refused. */
function Refused({ error }: { error: unknown }) {
  const failure = migrationRefusal(error)?.failure;
  if (!failure) return <Note tone="error" title="They were not tried.">{said(error)} The database is as before.</Note>;
  const { migration, message, detail, hint, sql, statement, statements } = failure;
  return (
    <>
      <Note tone="error" title={`Migration ${migration} would fail.`}>The database says:</Note>
      <Sql label="What the database says">{[message, detail, hint].filter(Boolean).join("\n")}</Sql>
      {sql && <><p>{order(statement ?? 1, statements ?? 1)}:</p><Sql label="The statement that fails">{sql}</Sql></>}
      <p>Nothing was changed. Someone may have made this change without a migration. Ask an assistant to correct the migration, or undo the change in the database. Then try again. The ones after it were not tried.</p>
    </>
  );
}

function TableLine({ table: { name, kind, changes, lock } }: { table: TriedTable }) {
  return (
    <li className="grid gap-0.5 border-b py-2 last:border-b-0">
      <span className="font-semibold wrap-anywhere">{kind} <code className="text-code">{name}</code></span>
      <span className="wrap-anywhere">{changes.join(". ")}</span>
      {lock && <span className="text-xs text-muted-foreground">While they are applied: {lock.says}{lock.known && ` (${lock.known})`}</span>}
    </li>
  );
}

function Worked({ answer, waiting }: { answer: Answer; waiting: Migration[] }) {
  const tables = triedTables(answer);
  const skipped = answer.unplanned ?? [];
  const named = skipped.map((v) => `${v} “${waiting.find((m) => m.version === v)?.name ?? ""}”`);
  return (
    <>
      <Note title={`${sayWorked(answer.migrations ?? [])}.`}>Everything was taken back, so the database is as before.</Note>
      {tables.length > 0 && <ul aria-label="What they change">{tables.map((t) => <TableLine key={t.name} table={t} />)}</ul>}
      {named.length > 0 && <p className="wrap-anywhere">{named.length === 1 ? "Migration" : "Migrations"} {listed(named)} {named.length === 1 ? "was not tried. It runs" : "were not tried. They run"} outside a transaction, so a try could not be undone.</p>}
      <p className="text-xs text-muted-foreground">The migrations that were tried wait up to 10 seconds for a table that is in use. After that they fail and change nothing.</p>
    </>
  );
}

/** What happened when the waiting migrations were tried. */
export function TriedCard({ answer, error, waiting, onHide }: { answer?: Answer; error: unknown; waiting: Migration[]; onHide: () => void }) {
  if (!answer && !error) return null;
  return (
    <Part title="What happened when they were tried" action={<Button variant="ghost" size="sm" onClick={onHide}>Hide</Button>}>
      {error ? <Refused error={error} /> : <Worked answer={answer!} waiting={waiting} />}
    </Part>
  );
}
