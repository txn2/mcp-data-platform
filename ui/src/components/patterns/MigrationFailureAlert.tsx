import type { MigrationFailure, MigrationRefusal } from "@/api/migrationFailure";
import { Alert } from "@/components/ui/alert";

/**
 * MigrationFailureAlert is a migration the database refused: which one, what
 * the database said, and the statement it was about. outcome says what the
 * refused action left unchanged.
 */
export function MigrationFailureAlert({ refusal, outcome }: { refusal: MigrationRefusal; outcome?: string }) {
  const { failure, staysApplied } = refusal;
  return (
    <Alert variant="destructive" className="block min-w-0 space-y-2 border-destructive/50 bg-destructive/5" data-testid="migration-failure">
      <p className="font-semibold">{title(failure)}</p>
      <div className="break-words">
        <p>{failure.message}</p>
        {failure.detail && <p className="text-muted-foreground">Detail: {failure.detail}</p>}
        {failure.hint && <p className="text-muted-foreground">Hint: {failure.hint}</p>}
      </div>
      {failure.statement && (
        <p className="text-xs text-muted-foreground">
          Statement {failure.statement} of {failure.statements}
        </p>
      )}
      {failure.sql && (
        <pre className="whitespace-pre-wrap break-words rounded-md border bg-background px-3 py-2 font-mono text-xs text-foreground">
          {failure.sql}
        </pre>
      )}
      {outcome && (
        <p className="text-muted-foreground">
          {outcome}
          {staysApplied && ` ${whatStays(staysApplied)}`}
        </p>
      )}
    </Alert>
  );
}

function title(f: MigrationFailure): string {
  return `Migration ${f.migration} failed (${[f.sqlstate, f.condition].filter(Boolean).join(", ")})`;
}

/** whatStays says which migrations applied before the failure are still applied. */
function whatStays(versions: number[]): string {
  if (versions.length === 0) return "No migration stays applied.";
  if (versions.length === 1) return `Migration ${versions[0]} stays applied.`;
  return `Migrations ${versions.slice(0, -1).join(", ")} and ${versions[versions.length - 1]} stay applied.`;
}
