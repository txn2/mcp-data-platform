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
      title={`Replace the secret of ${nameInTitle(client.name, "client")}?`}
      name={client.name}
      description={<><p>The current secret stops working immediately, so update the program right away.</p><p className="mt-2">People stay signed in until the program next needs the secret.</p></>}
      confirmLabel="Replace secret"
      busyLabel="Replacing…"
      cancelLabel="Cancel"
      destructive
      onConfirm={() => make.mutateAsync(client.client_id).then(onMade, (e: Error) => { throw new Error(`The secret could not be replaced: ${e.message}. The old secret still works.`); })}
    />
  );
}

function whoLosesIt({ people }: OAuthClient): string {
  if (people === 0) return "No one is signed in with this client. New sign-ins will be blocked.";
  return `${plural(people, "person is", "people are")} signed in with this client. ${people === 1 ? "This person is" : "They are"} signed out at the next request, and new sign-ins are blocked.`;
}

export function RevokeClient({ client, onClose }: { client: OAuthClient; onClose: () => void }) {
  const revoke = useRevokeOAuthClient();
  const run = async () => {
    await revoke.mutateAsync(client.client_id).catch((e: Error) => { throw new Error(`The client could not be revoked: ${e.message}.`); });
    toast({ text: `${nameInTitle(client.name, "client")} was revoked` });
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
      cancelLabel="Cancel"
      destructive
      onConfirm={run}
    />
  );
}
