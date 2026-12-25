import * as React from "react";

import type { OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { readKnowledge, useRemoveKnowledge, useSaveKnowledge, type CatalogKnowledge } from "@/api/admin/hooks/apiKnowledge";
import { refusedField } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { useKnowledgeLook } from "./useKnowledgeLook";
import { everyChoices, sayEvery } from "./words";

const DAY = 86_400;

/** The same checks as the server makes, so that a mistake is said while the form is open. */
export function checkKnowledgeAddress(text: string): string {
  let url: URL;
  try {
    url = new URL(text.trim());
  } catch {
    return "Type a full address that starts with https://.";
  }
  if (url.username || url.password) return "Type the address without a name and a password. A key can stand at its end, such as ?key=….";
  return url.protocol === "https:" ? "" : "Type a full address that starts with https://.";
}

interface Draft {
  every: string;
  asks: "yes" | "no";
}
const draftOf = (k: CatalogKnowledge): Draft => ({ every: String(k.configured ? k.refresh_interval_seconds : DAY), asks: k.configured && !k.hold ? "no" : "yes" });

const standOf = (k: CatalogKnowledge) => ({ k, version: k.revision ?? "" });
type Stand = ReturnType<typeof standOf>;

const differ = ({ k: was }: Stand, { k: now }: Stand) => [
  ...(was.url === now.url ? [] : [{ label: "Web address", theirs: now.url || "None" }]),
  ...(was.refresh_interval_seconds === now.refresh_interval_seconds ? [] : [{ label: "Look for updates", theirs: sayEvery(now.refresh_interval_seconds) }]),
  ...(was.hold === now.hold ? [] : [{ label: "When there is an update", theirs: now.hold ? "Ask me first" : "Use it at once" }]),
];

function refusalOf(error: Error | null): { refused?: string; failure?: string } {
  if (!error) return {};
  return refusedField(error) === "url" ? { refused: error.message } : { failure: `It was not saved: ${error.message}` };
}

const Buttons = ({ onClose, reason, saving }: { onClose: () => void; reason?: string; saving: boolean }) => (
  <><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={reason} busy={saving && "Saving…"}>Save</Button></>
);

/** Where the vendor publishes its pages and automations, and what happens with an update. */
export function KnowledgeForm({ catalog, knowledge, onClose }: { catalog: OneCatalog; knowledge: CatalogKnowledge; onClose: () => void }) {
  const had = knowledge.configured;
  // Null: the address stays. It is not shown whole, so it can only be typed anew.
  const [url, setUrl] = React.useState<string | null>(had ? null : "");
  const [draft, setDraft] = React.useState(() => draftOf(knowledge));
  const [removing, setRemoving] = React.useState(false);
  const save = useSaveKnowledge(catalog.id);
  const look = useKnowledgeLook(catalog.id);
  const first = useSavedFirst({ start: standOf(knowledge), read: async () => standOf(await readKnowledge(catalog.id)), differ, onTheirs: ({ k }) => setDraft(draftOf(k)) });
  const { k } = first.based;
  const changed = JSON.stringify(draft) !== JSON.stringify(draftOf(k));
  const dirty = Boolean(url) || changed;
  const { refused, failure } = refusalOf(save.error);
  const saved = () => {
    onClose();
    if (url === null) return;
    toast({ text: k.trusted ? "The address is saved. The portal reads the file now." : "The address is saved. Now trust a connection." });
    if (k.trusted) look.start();
  };
  const send = () => {
    if (had && !dirty) return onClose();
    return save.mutate({ was: k, input: { ...(url !== null && { url: url.trim() }), hold: draft.asks === "yes", refresh_interval_seconds: Number(draft.every) } }, {
      onSuccess: saved,
      onError: (e) => void first.caught(e).then((clash) => clash && save.reset()),
    });
  };
  return (
    <>
      <Sheet
        open
        title={had ? "Where the knowledge comes from" : "Add the knowledge of the vendor"}
        onClose={onClose}
        dirty={dirty}
        busy={save.isPending}
        onSubmit={send}
        failure={first.note ?? failure}
        footer={<Buttons onClose={onClose} reason={first.note ? "Choose first which values to keep." : undefined} saving={save.isPending} />}
      >
        {url === null
          ? <Address url={k.url} onChange={() => setUrl("")} onRemove={() => setRemoving(true)} />
          : <TextField label={had ? "New web address" : "Web address"} required missing="Type the address." max={2048} example="https://knowledge.example.com/portal.zip" help="A ZIP or TAR.GZ file that the vendor made for this portal. If the address holds a key, only administrators see the address, without the key." value={url} onChange={(v) => { setUrl(v); if (save.isError) save.reset(); }} check={checkKnowledgeAddress} error={refused} />}
        <RadioField label="Look for updates" value={draft.every} onChange={(every) => setDraft({ ...draft, every })} options={everyChoices(k.refresh_interval_seconds || DAY)} />
        <RadioField label="When there is an update" value={draft.asks} onChange={(asks) => setDraft({ ...draft, asks })} options={[{ value: "yes", label: "Ask me first", help: "The old pages stay until you decide." }, { value: "no", label: "Use it at once", help: "You can see later what changed." }]} />
      </Sheet>
      {removing && <RemoveAddress catalog={catalog} knowledge={k} onKeep={() => setRemoving(false)} onRemoved={onClose} />}
    </>
  );
}

function Address({ url, onChange, onRemove }: { url: string; onChange: () => void; onRemove: () => void }) {
  return (
    <div role="group" aria-label="Web address" className="grid gap-1.5">
      <b>Web address</b>
      <span className="wrap-anywhere">{url}</span>
      <div className="flex gap-2">
        <Button type="button" variant="outline" onClick={onChange}>Change</Button>
        <Button type="button" variant="ghost" onClick={onRemove}>Remove…</Button>
      </div>
    </div>
  );
}

function RemoveAddress({ catalog, knowledge: k, onKeep, onRemoved }: { catalog: OneCatalog; knowledge: CatalogKnowledge; onKeep: () => void; onRemoved: () => void }) {
  const remove = useRemoveKnowledge(catalog.id);
  const run = async () => {
    await remove.mutateAsync(k.revision).catch((e: Error) => { throw new Error(`The address was not removed: ${e.message}`); });
    toast({ text: "The address was removed" });
    onRemoved();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onKeep}
      title="Remove the address?"
      description={
        <>
          <p>The portal looks for no more updates.{k.automations.length > 0 && " The templates are no longer offered. Automations that load a library keep running."}{k.pages.length > 0 && " The pages stay. Hide a page if nobody should see it."}{k.pending && " The update that waits is thrown away."}</p>
          <p className="mt-2">This cannot be undone.</p>
        </>
      }
      confirmLabel="Remove"
      cancelLabel="Keep it"
      destructive
      onConfirm={run}
    />
  );
}
