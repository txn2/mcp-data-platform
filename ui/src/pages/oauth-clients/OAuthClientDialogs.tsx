import { useState, type ReactNode } from "react";
import { useNewOAuthSecret, useRevokeOAuthClient, useSaveOAuthClient, type OAuthClient, type OAuthClientSecret } from "@/api/admin/hooks/oauthClients";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

function Failed({ error }: { error: Error | null }) {
  if (!error) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{error.message}</AlertDescription>
    </Alert>
  );
}

// EditDialog registers a client, or changes one's name and redirect URIs.
export function EditDialog({ client, onClose, onMade }: { client?: OAuthClient; onClose: () => void; onMade?: (made: OAuthClientSecret) => void }) {
  const save = useSaveOAuthClient(client?.client_id);
  const [name, setName] = useState(client?.name ?? "");
  const [uris, setURIs] = useState(client?.redirect_uris ?? [""]);
  const given = uris.map((u) => u.trim()).filter(Boolean);
  const submit = () =>
    save.mutate(
      { name: name.trim(), redirect_uris: given },
      { onSuccess: (c) => (c.client_secret && onMade ? onMade({ ...c, client_secret: c.client_secret }) : onClose()) },
    );
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[560px]">
        <DialogHeader>
          <DialogTitle>{client ? `Edit ${client.name}` : "Register a client"}</DialogTitle>
          <DialogDescription className="sr-only">The client's name and the addresses it signs people in from</DialogDescription>
        </DialogHeader>
        <form
          id="oauth-client"
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <div className="space-y-1">
            <Label htmlFor="oauth-client-name">Name</Label>
            <Input id="oauth-client-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <RedirectURIs uris={uris} onChange={setURIs} />
          <Failed error={save.error} />
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" form="oauth-client" disabled={!name.trim() || given.length === 0 || save.isPending}>
            {client ? "Save" : "Register"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RedirectURIs({ uris, onChange }: { uris: string[]; onChange: (uris: string[]) => void }) {
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Redirect URIs</legend>
      {uris.map((uri, i) => (
        <Input
          key={i}
          className="font-mono"
          aria-label={`Redirect URI ${i + 1}`}
          placeholder="https://app.example.com/oauth/callback"
          value={uri}
          onChange={(e) => onChange(uris.map((u, n) => (n === i ? e.target.value : u)))}
        />
      ))}
      <p className="text-xs text-muted-foreground">Copy these exactly from the program. An address that differs at all is refused.</p>
      {uris.length < 10 && (
        <Button type="button" size="sm" variant="outline" onClick={() => onChange([...uris, ""])}>
          Add another
        </Button>
      )}
    </fieldset>
  );
}

// SecretDialog shows a client's secret, the one time it can be seen: it closes
// on Done alone, not on a click outside it.
export function SecretDialog({ made, registered, onClose }: { made: OAuthClientSecret; registered: boolean; onClose: () => void }) {
  return (
    <Dialog open>
      <DialogContent className="sm:max-w-[560px]" showCloseButton={false}>
        <DialogHeader>
          <DialogTitle>{registered ? `${made.name} is registered` : `${made.name} has a new secret`}</DialogTitle>
          <DialogDescription className="sr-only">The client's ID and secret</DialogDescription>
        </DialogHeader>
        <Value id="oauth-client-id" label="Client ID" value={made.client_id} copy="Copy ID" />
        <Value id="oauth-client-secret" label="Client secret" value={made.client_secret} copy="Copy secret" />
        <Alert variant="warning">
          <AlertDescription>Copy the secret now. It is not shown again; if it is lost, make a new one.</AlertDescription>
        </Alert>
        <DialogFooter>
          <Button onClick={onClose}>Done</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function Value({ id, label, value, copy }: { id: string; label: string; value: string; copy: string }) {
  const [copied, setCopied] = useState(false);
  const write = () => void navigator.clipboard?.writeText(value).then(() => setCopied(true), () => setCopied(false));
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <div className="flex gap-2">
        <Input id={id} readOnly className="font-mono" value={value} onFocus={(e) => e.target.select()} />
        <Button type="button" variant="outline" onClick={write}>
          {copied ? "Copied" : copy}
        </Button>
      </div>
    </div>
  );
}

export function NewSecretDialog({ client, onClose, onMade }: { client: OAuthClient; onClose: () => void; onMade: (made: OAuthClientSecret) => void }) {
  const make = useNewOAuthSecret();
  return (
    <Confirm
      title={`Make a new secret for ${client.name}?`}
      text={`The current secret stops working at once. ${client.name} cannot sign anyone in until it has the new one.`}
      error={make.error}
      onClose={onClose}
    >
      <Button disabled={make.isPending} onClick={() => make.mutate(client.client_id, { onSuccess: onMade })}>
        Make new secret
      </Button>
    </Confirm>
  );
}

export function RevokeDialog({ client, onClose }: { client: OAuthClient; onClose: () => void }) {
  const revoke = useRevokeOAuthClient();
  return (
    <Confirm
      title={`Revoke ${client.name}?`}
      text="Everyone using it is signed out of it at once, and it cannot sign anyone in again. This cannot be undone."
      error={revoke.error}
      onClose={onClose}
    >
      <Button variant="destructive" disabled={revoke.isPending} onClick={() => revoke.mutate(client.client_id, { onSuccess: onClose })}>
        Revoke
      </Button>
    </Confirm>
  );
}

function Confirm({ title, text, error, onClose, children }: { title: string; text: string; error: Error | null; onClose: () => void; children: ReactNode }) {
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{text}</DialogDescription>
        </DialogHeader>
        <Failed error={error} />
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          {children}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
