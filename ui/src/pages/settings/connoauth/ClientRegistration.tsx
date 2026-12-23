import { useState } from "react";
import { AlertCircle } from "lucide-react";
import { useRegisterConnectionClient } from "@/api/admin/hooks";
import type {
  ClientRegistration,
  ConnectionOAuthStatus,
} from "@/api/admin/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatActionError, formatDateTime, formatInWords } from "./format";

// What the OAuth status card shows for a client the platform registered itself
// (#3249): how it is registered, whether it is signed in, and the way to
// register again.

/** RegistrationBadge says which step the connection waits for, if any. */
export function RegistrationBadge({
  status,
}: {
  status: ConnectionOAuthStatus;
}) {
  if (status.registration?.needs_registration) {
    return <Badge variant="danger">Needs a new registration</Badge>;
  }
  if (!status.token_acquired || status.needs_reauth) {
    return <Badge variant="warning">Needs sign-in</Badge>;
  }
  return <Badge variant="success">Connected</Badge>;
}

/** LostRegistration says why signing in again cannot help. */
export function LostRegistration({
  name,
  registration,
}: {
  name: string;
  registration: ClientRegistration;
}) {
  if (!registration.needs_registration) return null;
  return (
    <Alert variant="destructive">
      <AlertCircle />
      <AlertTitle>{lostTitle(registration)}</AlertTitle>
      <AlertDescription>
        Calls through {name} fail until the platform registers again and someone
        signs in.
      </AlertDescription>
    </Alert>
  );
}

function lostTitle(registration: ClientRegistration): string {
  if (!registration.method) return "The platform is not registered yet";
  const expires = Date.parse(registration.secret_expires_at ?? "");
  if (expires <= Date.now()) return "This client's secret has expired";
  return "The sign-in service no longer knows this client";
}

/** RegistrationRows states the client and what it holds. */
export function RegistrationRows({
  status,
  registration,
}: {
  status: ConnectionOAuthStatus;
  registration: ClientRegistration;
}) {
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-1.5 text-sm">
      {clientRows(registration)
        .concat(registration.needs_registration ? [] : signInRows(status))
        .map(([label, value, mono]) => (
          <div key={label} className="contents">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className={mono ? "font-mono text-xs leading-5 break-all" : "break-words"}>
              {value}
            </dd>
          </div>
        ))}
    </dl>
  );
}

type Row = [label: string, value: string, mono?: boolean];

function clientRows(r: ClientRegistration): Row[] {
  if (!r.method) return [["Client", "Not registered"]];
  const document = r.method === "metadata_document";
  const rows: Row[] = [
    [
      "Client",
      document
        ? "Identified by the platform's metadata document"
        : "Registered automatically",
    ],
  ];
  if (r.registered_at) {
    const by = r.registered_by ? `, by ${r.registered_by}` : "";
    rows.push([
      document ? "Since" : "Registered",
      formatDateTime(r.registered_at) + by,
    ]);
  }
  if (r.issuer) rows.push(["Sign-in service", r.issuer, true]);
  if (r.client_id) rows.push(["Client id", r.client_id, true]);
  if (r.secret_expires_at) {
    rows.push(["Client secret", `Expires ${formatDateTime(r.secret_expires_at)}`]);
  }
  return rows;
}

function signInRows(status: ConnectionOAuthStatus): Row[] {
  if (!status.token_acquired) return [["Signed in", "Not yet"]];
  const when = status.authenticated_at
    ? formatInWords(status.authenticated_at)
    : "";
  return [
    [
      "Signed in",
      [status.authenticated_by, when].filter(Boolean).join(", ") || "Yes",
    ],
    ["Access token", accessToken(status.expires_at)],
    ["Refresh token", status.has_refresh_token ? "Held" : "None"],
  ];
}

function accessToken(expiresAt?: string): string {
  if (!expiresAt) return "Held";
  const past = Date.parse(expiresAt) <= Date.now();
  return `${past ? "Expired" : "Expires"} ${formatInWords(expiresAt)}`;
}

/**
 * RegisterAgain registers a new client after asking. A client known by the
 * metadata document has nothing to repeat, unless the service stopped
 * accepting it.
 */
export function RegisterAgain({
  kind,
  name,
  registration,
}: {
  kind: string;
  name: string;
  registration: ClientRegistration;
}) {
  const [asking, setAsking] = useState(false);
  const register = useRegisterConnectionClient();
  if (
    registration.method === "metadata_document" &&
    !registration.needs_registration
  ) {
    return null;
  }
  const label = registration.method ? "Register again" : "Register";
  const open = (next: boolean) => {
    register.reset();
    setAsking(next);
  };
  return (
    <>
      <Button
        type="button"
        size="xs"
        variant={registration.needs_registration ? "default" : "outline"}
        onClick={() => open(true)}
      >
        {label}
      </Button>
      <ConfirmDialog
        open={asking}
        onOpenChange={open}
        title={registration.method ? `Register ${name} again?` : `Register ${name}?`}
        description={`The platform registers a new client with ${hostOf(registration.issuer)} and forgets the one it has. The connection stops working until you sign in again with Connect.`}
        confirmLabel={label}
        loading={register.isPending}
        error={
          register.error
            ? formatActionError(register.error, "The platform could not register")
            : undefined
        }
        onConfirm={() =>
          register.mutate({ kind, name }, { onSuccess: () => setAsking(false) })
        }
      />
    </>
  );
}

function hostOf(issuer?: string): string {
  try {
    return new URL(issuer ?? "").host;
  } catch {
    return "the server's sign-in service";
  }
}
