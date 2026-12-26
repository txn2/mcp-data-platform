import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { changesData, sayLoss, splitSql } from "./sql";

const CUT = 240;

/** One query that changes data, with its place among all, which the result names too. */
function QueryItem({ sql, at }: { sql: string; at?: number }) {
  const loss = sayLoss(sql);
  return (
    <li className="grid gap-1.5">
      {at !== undefined && <span className="font-semibold">Query {at}</span>}
      <pre className="rounded-md bg-muted px-3 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere">{sql.length > CUT ? `${sql.slice(0, CUT)}…` : sql}</pre>
      {sql.length > CUT && <span className="text-xs text-muted-foreground">Only the beginning is shown. Total length: {sayCount(sql.length)} characters.</span>}
      {loss && <Note tone="error" title={loss} />}
    </li>
  );
}

function howMany(changing: number, all: number): string {
  if (all === 1) return "This query changes";
  return changing === 1 ? `1 of ${all} queries changes` : `${changing} of ${all} queries change`;
}

/** Asked before every run that may change data. It names each query that does, and each one that takes away a whole table. */
export function RunQuestion({ sql, name, onClose, onRun }: { sql: string; name: string; onClose: () => void; onRun: () => void }) {
  const queries = splitSql(sql);
  const changing = queries.filter(changesData);
  const some = changing.length > 0;
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={some ? `Change the data of ${name}?` : "Run with changes allowed?"}
      description={some ? (
        <div className="grid gap-2">
          <p>{howMany(changing.length, queries.length)} the real database:</p>
          <ol aria-label="Queries to run" tabIndex={0} className="grid max-h-80 gap-3 overflow-y-auto outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{queries.map((q, i) => changesData(q) && <QueryItem key={i} sql={q} at={queries.length > 1 ? i + 1 : undefined} />)}</ol>
          <p><b>This cannot be undone.</b></p>
        </div>
      ) : <p>No changes were found in the query, but a function that it calls can still change the database. To prevent changes, turn on “Read-only”.</p>}
      confirmLabel="Run"
      destructive={some}
      onConfirm={() => { onClose(); onRun(); }}
    />
  );
}
