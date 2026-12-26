import { useNewOAuthSecret, useRevokeOAuthClient, type OAuthClient, type OAuthClientSecret } from "@/api/admin/hooks/oauthClients";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";

export function NewSecret({ client, onClose, onMade }: { client: OAuthClient; onClose: () => void; onMade: (made: OAuthClientSecret) => void }) {
  const make = useNewOAuthSecret();
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Make a new secret for ${nameInTitle(client.name, "client")}?`}
      name={client.name}
      description={<><p>The one in use stops working at once. Paste the new one into the program right away.</p><p className="mt-2">People stay signed in until the program next needs the secret.</p></>}
      confirmLabel="Make a new secret"
      busyLabel="Making…"
      cancelLabel="Keep the old one"
      destructive
      onConfirm={() => make.mutateAsync(client.client_id).then(onMade, (e: Error) => { throw new Error(`No new secret was made: ${e.message}. The old one still works.`); })}
    />
  );
}

function whoLosesIt({ people }: OAuthClient): string {
  if (people === 0) return "Nobody is signed in through it now, and nobody will be able to sign in.";
  return `${plural(people, "person is", "people are")} signed in through it. ${people === 1 ? "They are" : "All of them are"} signed out at the next request, and nobody can sign in through it.`;
}

export function RevokeClient({ client, onClose }: { client: OAuthClient; onClose: () => void }) {
  const revoke = useRevokeOAuthClient();
  const run = async () => {
    await revoke.mutateAsync(client.client_id).catch((e: Error) => { throw new Error(`The client was not revoked: ${e.message}.`); });
    toast({ text: `${nameInTitle(client.name, "client")} is revoked` });
    onClose();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Revoke ${nameInTitle(client.name, "client")}?`}
      name={client.name}
      description={
        <>
          <p>{whoLosesIt(client)}</p>
          {client.source === "registered_itself" && <p className="mt-2">The program can register itself again when someone connects it.</p>}
          <p className="mt-2">This cannot be undone.</p>
        </>
      }
      confirmLabel="Revoke"
      cancelLabel="Keep it"
      destructive
      onConfirm={run}
    />
  );
}
