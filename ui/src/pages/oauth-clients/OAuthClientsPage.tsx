import { useState } from "react";
import { useOAuthClients, type OAuthClient, type OAuthClientSecret } from "@/api/admin/hooks/oauthClients";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { EditDialog, NewSecretDialog, RevokeDialog, SecretDialog } from "./OAuthClientDialogs";

// OAuthClientsPage is the programs that sign people in to the platform (#2958).

type Open = { kind: "register" } | { kind: "edit" | "secret" | "revoke"; client: OAuthClient } | { kind: "shown"; made: OAuthClientSecret; registered: boolean };

export function OAuthClientsPage() {
  const { data, isError } = useOAuthClients();
  const [open, setOpen] = useState<Open | null>(null);
  const clients = data?.clients ?? [];
  const on = data?.enabled ?? false;
  return (
    <>
      <Notices failed={isError} off={data?.enabled === false} />
      <SectionCard
        title="OAuth clients"
        action={
          on && (
            <Button size="sm" onClick={() => setOpen({ kind: "register" })}>
              Register client
            </Button>
          )
        }
      >
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">Programs that sign people in to this platform.</p>
          {data && clients.length === 0 && <p className="py-6 text-center text-sm">No clients yet</p>}
          {clients.length > 0 && <ClientTable clients={clients} on={on} onOpen={setOpen} />}
        </div>
      </SectionCard>
      <Dialogs open={open} onOpen={setOpen} />
    </>
  );
}

function Notices({ failed, off }: { failed: boolean; off: boolean }) {
  return (
    <>
      {failed && (
        <Alert variant="destructive">
          <AlertDescription>The OAuth clients could not be read.</AlertDescription>
        </Alert>
      )}
      {off && (
        <Alert variant="warning" className="mb-4">
          <AlertTitle>Sign-in through OAuth clients is off</AlertTitle>
          <AlertDescription>Whoever runs this platform turns it on in its configuration.</AlertDescription>
        </Alert>
      )}
    </>
  );
}

function Dialogs({ open, onOpen }: { open: Open | null; onOpen: (o: Open | null) => void }) {
  const close = () => onOpen(null);
  switch (open?.kind) {
    case "register":
      return <EditDialog onClose={close} onMade={(made) => onOpen({ kind: "shown", made, registered: true })} />;
    case "edit":
      return <EditDialog client={open.client} onClose={close} />;
    case "secret":
      return <NewSecretDialog client={open.client} onClose={close} onMade={(made) => onOpen({ kind: "shown", made, registered: false })} />;
    case "revoke":
      return <RevokeDialog client={open.client} onClose={close} />;
    case "shown":
      return <SecretDialog made={open.made} registered={open.registered} onClose={close} />;
    default:
      return null;
  }
}

const day = (iso: string) => new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });

function ClientTable({ clients, on, onOpen }: { clients: OAuthClient[]; on: boolean; onOpen: (o: Open) => void }) {
  return (
    <div className="overflow-x-auto">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Client ID</TableHead>
            <TableHead>Redirect URIs</TableHead>
            <TableHead>Added</TableHead>
            <TableHead />
          </TableRow>
        </TableHeader>
        <TableBody>
          {clients.map((c) => (
            <TableRow key={c.client_id} data-testid={`oauth-client-${c.client_id}`}>
              <TableCell className="whitespace-normal break-words">{c.name}</TableCell>
              <TableCell className="break-all font-mono text-sm">{c.client_id}</TableCell>
              <TableCell className="whitespace-normal">
                <span className="break-all font-mono text-sm">{c.redirect_uris[0]}</span>
                {c.redirect_uris.length > 1 && (
                  <span className="block text-xs text-muted-foreground" title={c.redirect_uris.slice(1).join("\n")}>
                    and {c.redirect_uris.length - 1} more
                  </span>
                )}
              </TableCell>
              <TableCell>
                <Added client={c} />
              </TableCell>
              <TableCell>{on && <Actions client={c} onOpen={onOpen} />}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

const SOURCES: Partial<Record<OAuthClient["source"], string>> = {
  configuration: "Configuration file",
  removed_configuration: "Removed from the configuration file",
  registered_itself: "Registered itself",
};

function Added({ client: c }: { client: OAuthClient }) {
  if (c.revoked_at) {
    return (
      <>
        <Badge variant="danger">Revoked</Badge>
        <span className="block text-xs text-muted-foreground">
          {day(c.revoked_at)} {c.revoked_by}
        </span>
      </>
    );
  }
  const source = SOURCES[c.source];
  if (source) return <Badge variant={c.source === "removed_configuration" ? "warning" : "muted"}>{source}</Badge>;
  return (
    <>
      {day(c.added_at)}
      <span className="block text-xs text-muted-foreground">{c.added_by}</span>
    </>
  );
}

function Actions({ client, onOpen }: { client: OAuthClient; onOpen: (o: Open) => void }) {
  if (client.revoked_at) return null;
  if (client.source === "configuration") return <span className="text-sm text-muted-foreground">Read-only</span>;
  const button = (kind: "edit" | "secret" | "revoke", text: string) => (
    <Button size="sm" variant="outline" aria-label={`${text} ${client.name}`} onClick={() => onOpen({ kind, client })}>
      {text}
    </Button>
  );
  return (
    <div className="flex justify-end gap-2">
      {client.source === "portal" && button("edit", "Edit")}
      {client.source === "portal" && button("secret", "New secret")}
      {button("revoke", "Revoke")}
    </div>
  );
}
