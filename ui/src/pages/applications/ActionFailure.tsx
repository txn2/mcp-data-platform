import { migrationRefusal } from "@/api/migrationFailure";
import { MigrationFailureAlert } from "@/components/patterns/MigrationFailureAlert";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { errorText } from "./applicationFormat";

/**
 * ActionFailure is why an action on an application was refused: the database's
 * own account when a migration failed, and the refusal's sentence otherwise.
 * outcome says what a failed migration left unchanged.
 */
export function ActionFailure({ error, fallback, outcome }: { error: unknown; fallback: string; outcome?: string }) {
  if (!error) return null;
  const refusal = migrationRefusal(error);
  if (refusal) return <MigrationFailureAlert refusal={refusal} outcome={outcome} />;
  return (
    <Alert variant="destructive">
      <AlertDescription>{errorText(error, fallback)}</AlertDescription>
    </Alert>
  );
}
