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
      <Note tone="warn" title="This key does not work.">
        It was made while the address of its owner was not verified. Ask {ownerName(k)} whether the key is theirs. If it is, confirm it. If not, delete it.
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
    <Note tone="warn" title={<>This key acted as {name} before and now acts as itself, {k.address}.</>}>
      If a program should act as that person, make a key that belongs to them and use it instead.
      <Buttons>
        <Button type="button" variant="outline" onClick={() => onDo({ what: "confirm", k })}>It is right as it is…</Button>
        <Button type="button" variant="outline" className="max-w-full" onClick={() => onDo({ what: "make", owner: contact })}><span className="truncate">Make a key for {name}…</span></Button>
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
      toast({ text: theirs ? `The key ${title} works now, for ${ownerName(k)}` : `The key ${title} stays as it is` });
      onClose();
    },
    (e: Error) => { throw new Error(`The key was not confirmed: ${e.message}`); },
  );
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={theirs ? `Confirm the key ${title}?` : `Leave the key ${title} as it is?`}
      name={k.label}
      description={theirs
        ? <><p>It works from then on as {ownerName(k)}{k.owner && ownerName(k) !== k.owner.email && ` (${k.owner.email})`}: whoever has the key can do what they can do. Confirm it only if they told you that the key is theirs.</p><p className="mt-2">This cannot be undone. You can still delete the key.</p></>
        : <p>It goes on as itself, {k.address}, and not as {k.contact}. It is not pointed out any more.</p>}
      confirmLabel={theirs ? "Confirm the key" : "Leave it as it is"}
      busyLabel="Saving…"
      onConfirm={run}
    />
  );
}
