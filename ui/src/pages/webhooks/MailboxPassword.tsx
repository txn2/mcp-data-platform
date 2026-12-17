import { useState } from "react";
import { AlertTriangle } from "lucide-react";
import { useUpdateWebhookSource } from "@/api/admin/hooks";
import type { WebhookSource } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { fromSource, toInput } from "./webhookForm";

// MailboxPassword is a mailbox source whose password one named person sets
// from their Profile page (#3129): it waits, unchecked and with no
// connection, until they have; then an administrator enables it. Nobody can
// read the password back: the page says only that it is set, by whom and
// when.

/** passwordWhen is when a password was set, as the page shows it. */
export function passwordWhen(iso: string | undefined): string {
  if (!iso) return "";
  return new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

export function MailboxPassword({ source, onEdit }: { source: WebhookSource; onEdit: () => void }) {
  const a = source.auth;
  const update = useUpdateWebhookSource(source.name);
  const [refusal, setRefusal] = useState<string | null>(null);
  if (source.config.input !== "imap" || !a.secret_setter) return null;
  const host = source.config.imap?.host ?? "the mail server";
  const enable = () => {
    setRefusal(null);
    const body = toInput({ ...fromSource(source), enabled: true }, false);
    update.mutate(body, { onError: (e) => setRefusal(e instanceof Error ? e.message : "The source could not be enabled.") });
  };
  return (
    <SectionCard title="Password">
      <div className="space-y-3" data-testid="mailbox-password">
        {!a.secret_set && <WaitingAlert setter={a.secret_setter} host={host} />}
        <PasswordFacts auth={a} />
        <PasswordActions
          set={!!a.secret_set}
          enabled={source.enabled}
          pending={update.isPending}
          onEnable={enable}
          onEdit={onEdit}
        />
        {refusal && (
          <Alert variant="destructive">
            <AlertTitle>The source was not enabled</AlertTitle>
            <AlertDescription>{refusal}</AlertDescription>
          </Alert>
        )}
      </div>
    </SectionCard>
  );
}

type Auth = WebhookSource["auth"];

/** passwordState is the Password line: who set it and when, set, or not set. */
function passwordState(a: Auth): string {
  if (!a.secret_set) return "Not set";
  return a.secret_set_by ? `Set by ${a.secret_set_by} · ${passwordWhen(a.secret_set_at)}` : "Set";
}

/** WaitingAlert says the source waits for the named person's password. */
function WaitingAlert({ setter, host }: { setter?: string; host: string }) {
  return (
    <Alert variant="warning">
      <AlertTriangle aria-hidden />
      <AlertTitle>Waiting for a password</AlertTitle>
      <AlertDescription>
        {setter} sets the password for this mailbox from their Profile page. Until then the source is not
        checked and opens no connection to {host}.
      </AlertDescription>
    </Alert>
  );
}

/** PasswordFacts is whether the password is set and who sets it. */
function PasswordFacts({ auth: a }: { auth: Auth }) {
  return (
    <dl className="grid gap-3 text-xs sm:grid-cols-2">
      <div>
        <dt className="text-muted-foreground">Password</dt>
        <dd className="mt-0.5">{passwordState(a)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Sets it</dt>
        <dd className="mt-0.5">{a.secret_setter}</dd>
      </div>
    </dl>
  );
}

/** PasswordActions are Enable, Replace password, and the note beside them. */
function PasswordActions({
  set,
  enabled,
  pending,
  onEnable,
  onEdit,
}: {
  set: boolean;
  enabled: boolean;
  pending: boolean;
  onEnable: () => void;
  onEdit: () => void;
}) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        {!enabled && (
          <Button type="button" size="sm" onClick={onEnable} disabled={!set || pending}>
            Enable
          </Button>
        )}
        {set ? (
          <Button type="button" size="sm" variant="outline" onClick={onEdit}>
            Replace password
          </Button>
        ) : (
          <span className="text-xs text-muted-foreground">Enable: needs a password first</span>
        )}
      </div>
      {set && (
        <p className="text-xs text-muted-foreground">
          Administrators can replace the password too. Nobody can read it back: the page shows only that it is set, by
          whom and when.
        </p>
      )}
    </>
  );
}
