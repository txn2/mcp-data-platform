import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { giveTo, type Given, type OwnedKind } from "@/api/admin/hooks/owner";
import { undoChange } from "@/api/changes";
import { againAssets } from "@/api/portal/hooks/assetList";
import { useNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { plural } from "@/lib/values";
import { useChangeMany, type Partly } from "../list/partly";

export interface Owned {
  id: string;
  name: string;
  owner_email: string;
  /** "left" and "key" own nothing that they could go on opening. */
  owner_state?: string;
}

const isPerson = (o: Owned) => o.owner_email !== "" && o.owner_state !== "left" && o.owner_state !== "key";

/** What the new owner can do, and what goes with it. */
function sayEffect(kind: OwnedKind, one: boolean, kept: boolean): string {
  const them = one ? "it" : "them";
  if (kind === "collection") return `The owner can change, share and delete ${them}, and may view every asset inside. The assets keep their own owners.`;
  const leaves = one ? " It leaves the collections of its earlier owner." : " They leave the collections of their earlier owners.";
  return `The owner can change, share and delete ${them}.${kept ? "" : leaves}`;
}

/** The people inside the company. The one who owns all of them now cannot be chosen again. */
function useNewOwners(items: Owned[], owners: string[]) {
  const people = usePeopleSource();
  const sole = owners.length === 1 && items.every(isPerson) ? owners[0] : undefined;
  return { ...people, items: people.items?.filter((p) => !p.mark?.includes("External")).map((p) => (p.id === sole ? { ...p, reason: "Owner now" } : p)) };
}

/** Whether whoever owns them now can go on opening them. */
function KeepAccess({ kind, owners, one, value, onChange }: { kind: OwnedKind; owners: string[]; one: boolean; value: boolean; onChange: (keep: boolean) => void }) {
  const names = useNames(owners);
  const [first] = owners as [string];
  return (
    <SwitchField
      label={owners.length === 1 ? `${names[first] ?? first} can still open ${one ? "it" : "them"}` : "The present owners can still open them"}
      help={`Without this, they lose access unless it is shared with them.${kind === "asset" ? " It then also leaves their collections." : ""}`}
      value={value}
      onChange={onChange}
    />
  );
}

/** Gives assets or collections to somebody else. For administrators. */
export function ChangeOwner<T extends Owned>({ kind, items, onClose, onDone }: { kind: OwnedKind; items: T[]; onClose: () => void; onDone: (applied: string[], left: Partly<T> | null) => void }) {
  const qc = useQueryClient();
  const [person, setPerson] = useState<PickItem | null>(null);
  const [keep, setKeep] = useState(true);
  const owners = [...new Set(items.filter(isPerson).map((o) => o.owner_email.toLowerCase()))];
  const source = useNewOwners(items, owners);
  const one = items.length === 1;
  const kept = keep && owners.length > 0;
  const state = useChangeMany<T, Given>(items, {
    nouns: [kind, `${kind}s`],
    after: () => againAssets(qc),
    onDone,
    send: async (ids, given) => {
      const done = await giveTo(kind, ids, given);
      const { undo } = done;
      return { ...done, undo: undo && (() => undoChange(undo)) };
    },
  });
  const send = () => person && state.run({ email: person.email ?? person.id, keep_access: kept }, { done: (what) => `${person.name} is the owner of ${what} now`, did: "changed" });
  return (
    <Sheet
      open
      kind="small"
      title="Change the owner"
      about={one ? `“${items[0]!.name}”` : plural(items.length, kind)}
      dirty={person !== null}
      busy={state.busy}
      onClose={onClose}
      onSubmit={send}
      failure={state.failure && <Note tone="error" title="The owner was not changed">{state.failure}</Note>}
      footer={<><Button type="button" variant="outline" disabled={state.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={state.busy && "Changing…"}>Change the owner</Button></>}
    >
      <PickOneField label="New owner" required missing="Choose a person." help={sayEffect(kind, one, owners.length > 0)} source={source} known={person ? [person] : []} value={person?.id ?? null} onChange={(_, item) => setPerson(item)} />
      {owners.length > 0 && <KeepAccess kind={kind} owners={owners} one={one} value={keep} onChange={setKeep} />}
    </Sheet>
  );
}
