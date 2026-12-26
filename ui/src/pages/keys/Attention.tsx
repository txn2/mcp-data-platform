import { useConfirmKey, type ApiKey } from "@/api/admin/hooks/apiKeys";
import { useName } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import type { KeyDoing } from "./doing";
import { ownerName } from "./words";

const Buttons = ({ children }: { children: React.ReactNode }) => <div className="mt-2.5 flex flex-wrap gap-2">{children}</div>;

/** What an administrator has to decide about a key after the upgrade, with the ways to do it. */
export function AttentionNote({ k, onDo }: { k: ApiKey; onDo: (doing: KeyDoing) => void }) {
  if (k.attention === "unconfirmed") {
    return (
      <Note tone="warn" title="This key is not active.">
        This key was created before the owner’s email address was verified. Ask {ownerName(k)} whether it is their key, then confirm or delete it.
        <Buttons>
          <Button type="button" variant="outline" onClick={() => onDo({ what: "confirm", k })}>Confirm…</Button>
          <Button type="button" variant="outline" onClick={() => onDo({ what: "delete", keys: [k] })}>Delete…</Button>
        </Buttons>
      </Note>
    );
  }
  return k.attention === "was_contact" && k.contact ? <ActedAs k={k} contact={k.contact} onDo={onDo} /> : null;
}

function ActedAs({ k, contact, onDo }: { k: ApiKey; contact: string; onDo: (doing: KeyDoing) => void }) {
  const name = useName(contact) ?? contact;
  return (
    <Note tone="warn" title={<>This key used to act as {name}. It now acts as {k.address}.</>}>
      If the program should act as {name}, create a key for {name} and use that key instead.
      <Buttons>
        <Button type="button" variant="outline" onClick={() => onDo({ what: "confirm", k })}>Dismiss…</Button>
        <Button type="button" variant="outline" className="max-w-full" onClick={() => onDo({ what: "make", owner: contact })}><span className="truncate">Create key for {name}…</span></Button>
      </Buttons>
    </Note>
  );
}

/** Ends what is pointed out about a key. For a person's key that also makes it work, so the question says for whom. */
export function ConfirmKey({ k, onClose }: { k: ApiKey; onClose: () => void }) {
  const confirm = useConfirmKey();
  const theirs = k.attention === "unconfirmed";
  const title = nameInTitle(k.label, "key");
  const run = () => confirm.mutateAsync(k.name).then(
    () => {
      toast({ text: theirs ? `The key ${title} is now active for ${ownerName(k)}` : `The notice for the key ${title} was dismissed` });
      onClose();
    },
    (e: Error) => { throw new Error(`The key could not be confirmed: ${e.message}`); },
  );
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={theirs ? `Confirm the key ${title}?` : `Dismiss the notice for the key ${title}?`}
      name={k.label}
      description={theirs
        ? <><p>The key will act as {ownerName(k)}{k.owner && ownerName(k) !== k.owner.email && ` (${k.owner.email})`}. Anyone who has the key gets the same permissions. Confirm it only if {ownerName(k)} told you that it is their key.</p><p className="mt-2">This cannot be undone. You can still delete the key.</p></>
        : <p>The key continues to act as {k.address}, not as {k.contact}. This notice is no longer shown.</p>}
      confirmLabel={theirs ? "Confirm key" : "Dismiss"}
      busyLabel="Saving…"
      onConfirm={run}
    />
  );
}
