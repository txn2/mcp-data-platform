import { useState } from "react";
import { useSetEnvironmentRules } from "@/api/portal/hooks/applicationEnvironments";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { errorText } from "./applicationFormat";
import { defaultSchema, envSchemaOf } from "./environmentModel";

// Moving an environment that shares its schema onto one of its own (#3151):
// the button shows on a sharing environment other than the last, and the
// dialog says what the new schema holds and where the rows stay.

/** MoveSchemaButton opens the move dialog for env. */
export function MoveSchemaButton({ detail, env }: { detail: ApplicationDetail; env: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button size="sm" variant="outline" className="h-6 px-2 text-xs" onClick={() => setOpen(true)}>
        Move to its own schema
      </Button>
      {open && <MoveSchemaDialog detail={detail} env={env} onClose={() => setOpen(false)} />}
    </>
  );
}

/** MoveSchemaDialog confirms the move and shows a refusal in place. */
export function MoveSchemaDialog({ detail, env, onClose }: { detail: ApplicationDetail; env: string; onClose: () => void }) {
  const app = detail.application;
  const move = useSetEnvironmentRules(app.id);
  const [failure, setFailure] = useState<string | null>(null);
  const shared = envSchemaOf(detail, env);
  const from = shared?.schema ?? app.schema;
  const to = defaultSchema(app.schema, env);
  const migrations = shared?.migration_version ?? 0;
  const confirm = () => {
    setFailure(null);
    move.mutate(
      { environment: env, own_schema: true },
      { onSuccess: onClose, onError: (e: unknown) => setFailure(refusal(env, errorText(e, `${env} could not be moved`))) },
    );
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Move {env} to its own schema?</DialogTitle>
          <DialogDescription>
            {env} gets the schema <span className="font-mono">{to}</span>, built from the application's{" "}
            {migrations > 0 ? `${migrations} migrations` : "migrations"}, with its own run role. The rows in{" "}
            <span className="font-mono">{from}</span> stay there with {shared?.shared ?? "the last environment"}. {env} starts with empty
            tables.
          </DialogDescription>
        </DialogHeader>
        <div role="note" className="rounded-lg border bg-muted/40 p-3 text-sm text-muted-foreground">
          A release or a script of {env} that is running now is not affected; the next one uses the new schema.
        </div>
        {failure && (
          <Alert variant="destructive">
            <AlertTitle>{env} was not moved</AlertTitle>
            <AlertDescription>{failure}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="ghost" onClick={onClose} disabled={move.isPending}>
            Cancel
          </Button>
          <Button onClick={confirm} disabled={move.isPending}>
            Move to its own schema
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** refusal is the server's reason without the "<env> was not moved: " the alert's title already says. */
function refusal(env: string, text: string): string {
  const lead = `${env} was not moved: `;
  if (!text.startsWith(lead)) return text;
  const rest = text.slice(lead.length);
  return rest.charAt(0).toUpperCase() + rest.slice(1) + (rest.endsWith(".") ? "" : ".");
}
