import { useState } from "react";
import { KeyRound } from "lucide-react";
import {
  useApplicationSecrets,
  useDeleteApplicationSecret,
  useSetSecretConnections,
  type ApplicationSecret,
} from "@/api/portal/hooks/applicationSecrets";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { errorText, formatWhen } from "./applicationFormat";
import { Field } from "./NewApplicationDialog";

// ApplicationSecrets is the application's own secrets (#3116): what its
// scripts stored with platform.secret_put, whom each is for, who set it and
// when, and the connections they may be sent through. A value is never
// shown. The owner and administrators see it and delete a secret; nobody
// else is shown the section.

interface Props {
  detail: ApplicationDetail;
  canEdit: boolean;
}

/** shownName is a secret's name as the panel lists it: with the person it is for. */
export function shownName(s: ApplicationSecret): string {
  return s.person ? `${s.name}/${s.person}` : s.name;
}

/** panelOf is what the panel shows before and after the secrets load. */
function panelOf(data: ReturnType<typeof useApplicationSecrets>["data"], appName: string) {
  return {
    prefix: data?.prefix ?? `app/${appName}/`,
    connections: data?.connections ?? [],
    secrets: data?.secrets ?? [],
  };
}

export function ApplicationSecrets({ detail, canEdit }: Props) {
  const app = detail.application;
  const { data, error } = useApplicationSecrets(app.id, canEdit);
  const [deleting, setDeleting] = useState<ApplicationSecret | null>(null);
  const [declaring, setDeclaring] = useState(false);
  if (!canEdit) return null;
  const { prefix, connections, secrets } = panelOf(data, app.name);
  return (
    <SectionCard
      id="application-secrets"
      title={
        <span className="flex items-center gap-2">
          <KeyRound className="size-4" aria-hidden />
          Secrets
        </span>
      }
      action={
        <Button size="sm" variant="outline" onClick={() => setDeclaring(true)}>
          Connections
        </Button>
      }
    >
      <div className="space-y-3">
        <SecretsNote prefix={prefix} connections={connections} />
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        )}
        <SecretsList secrets={secrets} connections={connections} onDelete={setDeleting} />
      </div>
      {deleting && (
        <DeleteSecretDialog
          app={app.id}
          secret={deleting}
          onClose={() => setDeleting(null)}
        />
      )}
      {declaring && (
        <ConnectionsDialog
          app={app.id}
          current={connections}
          onClose={() => setDeclaring(false)}
        />
      )}
    </SectionCard>
  );
}

/** SecretsNote says what the application's secrets are named and sent through. */
function SecretsNote({ prefix, connections }: { prefix: string; connections: string[] }) {
  return (
    <p className="text-sm text-muted-foreground">
      Names start with <span className="font-mono">{prefix}</span>
      {connections.length > 0 ? (
        <>
          {" "}
          and may be sent only through{" "}
          <span className="font-mono">{connections.join(", ")}</span>.
        </>
      ) : (
        ". No connection is chosen yet, so the application cannot store one."
      )}{" "}
      Values are never shown.
    </p>
  );
}

/** SecretsList is the stored secrets, or the sentence for none. */
function SecretsList({
  secrets,
  connections,
  onDelete,
}: {
  secrets: ApplicationSecret[];
  connections: string[];
  onDelete: (s: ApplicationSecret) => void;
}) {
  if (secrets.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        No secrets stored yet. The application stores one when a person
        enters it in one of its forms.
      </p>
    );
  }
  return (
    <div className="overflow-x-auto rounded-md border">
      <table className="w-full text-sm" data-testid="application-secrets">
        <thead>
          <tr className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
            <th className="px-3 py-2 font-medium">Name</th>
            <th className="px-3 py-2 font-medium">Set by</th>
            <th className="px-3 py-2 font-medium">When</th>
            <th className="px-3 py-2 font-medium">Used for</th>
            <th className="px-3 py-2 font-medium">Sent to</th>
            <th className="px-3 py-2" />
          </tr>
        </thead>
        <tbody>
          {secrets.map((s) => (
            <tr key={shownName(s)} className="border-b last:border-0">
              <td className="break-all px-3 py-2 font-mono text-xs">
                {shownName(s)}
              </td>
              <td className="px-3 py-2">{s.set_by}</td>
              <td className="px-3 py-2">{formatWhen(s.set_at)}</td>
              <td className="px-3 py-2">
                {s.person ? `For ${s.person}` : "The application"}
              </td>
              <td className="px-3 py-2 font-mono text-xs">
                {connections.join(", ")}
              </td>
              <td className="px-3 py-2 text-right">
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={`Delete ${shownName(s)}`}
                  onClick={() => onDelete(s)}
                >
                  Delete
                </Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function DeleteSecretDialog({
  app,
  secret,
  onClose,
}: {
  app: string;
  secret: ApplicationSecret;
  onClose: () => void;
}) {
  const del = useDeleteApplicationSecret(app);
  const [failure, setFailure] = useState<string | null>(null);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="break-all">
            Delete {shownName(secret)}?
          </DialogTitle>
        </DialogHeader>
        <p className="text-sm">
          {secret.person
            ? `Runs for ${secret.person} that use it fail until they enter it again.`
            : "Runs that use it fail until it is stored again."}
        </p>
        {failure && (
          <Alert variant="destructive">
            <AlertDescription>{failure}</AlertDescription>
          </Alert>
        )}
        <DialogFooter className="gap-2">
          <Button variant="ghost" onClick={onClose} disabled={del.isPending}>
            Cancel
          </Button>
          <Button
            variant="destructive"
            disabled={del.isPending}
            onClick={() =>
              del.mutate(
                { secret: secret.secret, person: secret.person },
                {
                  onSuccess: onClose,
                  onError: (e) =>
                    setFailure(errorText(e, "The secret could not be deleted")),
                },
              )
            }
          >
            Delete secret
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ConnectionsDialog({
  app,
  current,
  onClose,
}: {
  app: string;
  current: string[];
  onClose: () => void;
}) {
  const set = useSetSecretConnections(app);
  const [text, setText] = useState(current.join(", "));
  const [failure, setFailure] = useState<string | null>(null);
  const connections = text
    .split(",")
    .map((c) => c.trim())
    .filter((c) => c !== "");
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Connections for secrets</DialogTitle>
        </DialogHeader>
        <Field id="secret-connections" label="Connections">
          <Input
            id="secret-connections"
            className="font-mono"
            value={text}
            placeholder="zendesk-api"
            onChange={(e) => setText(e.target.value)}
          />
        </Field>
        <p className="text-xs text-muted-foreground">
          The application&apos;s secrets are sent only through these
          connections, separated by commas. Removing one stops its use at the
          next request.
        </p>
        {failure && (
          <Alert variant="destructive">
            <AlertDescription>{failure}</AlertDescription>
          </Alert>
        )}
        <DialogFooter className="gap-2">
          <Button variant="ghost" onClick={onClose} disabled={set.isPending}>
            Cancel
          </Button>
          <Button
            disabled={set.isPending}
            onClick={() =>
              set.mutate(
                { connections },
                {
                  onSuccess: onClose,
                  onError: (e) =>
                    setFailure(
                      errorText(e, "The connections could not be saved"),
                    ),
                },
              )
            }
          >
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
