import * as React from "react";
import { Mail } from "lucide-react";

import { searchNeverSignedIn, useAddressAnswer, useChangeAddress, type AddressAnswer, type UserPage } from "@/api/admin/hooks/users";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { firstOf, listed, nameOf } from "@/lib/peopleWords";
import type { PickSource } from "@/lib/picker";
import { addressItem } from "@/lib/pickerPeople";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import { callOf, saying } from "./words";

interface Props {
  user: UserPage;
  onClose: () => void;
}

/** Whole addresses that are typed, and those that were added and never signed in with. */
const ADDRESSES: PickSource = {
  word: ["address", "addresses"],
  placeholder: "Enter an email address",
  search: async (text, signal) => {
    const { users, total } = await searchNeverSignedIn(text, signal);
    return { items: users.map((u) => ({ id: u.address.toLowerCase(), name: u.address, detail: u.first_name || u.last_name ? `${nameOf(u)}, never signed in` : "Never signed in", icon: Mail })), total };
  },
  accept: (text) => addressItem(text, "Not used to sign in yet"),
  hint: "The list shows users who were added but have never signed in",
  oneWord: true,
};

function refusal({ refused }: AddressAnswer): string {
  const alias = refused?.alias;
  if (alias?.held_by) return `This address belongs to ${alias.held_by}. Remove it there first.`;
  if (alias?.signed_in) return `This address is used to sign in${alias.last_seen_at ? `, last ${sayWhen(new Date(alias.last_seen_at))}` : ""}. Users cannot be merged.`;
  return refused?.detail ? `${refused.detail.charAt(0).toUpperCase()}${refused.detail.slice(1)}.` : "";
}

/** Another address that somebody signs in with. Whoever has it has everything of this user. */
export function AddAddress({ user, onClose }: Props) {
  const [address, setAddress] = React.useState<string | null>(null);
  const answer = useAddressAnswer(user.email, address ?? "");
  const change = useChangeAddress(user.email);
  const refused = answer.data ? refusal(answer.data) : "";
  const submit = () => {
    if (!address || refused) return;
    change.mutate({ what: "add", address }, { onSuccess: () => { toast({ text: `The address was added. ${nameOf(user)} can now sign in with it.` }); onClose(); } });
  };
  return (
    <Sheet
      open
      kind="small"
      title="Add email address"
      about={nameOf(user)}
      onClose={onClose}
      dirty={address !== null}
      busy={change.isPending}
      onSubmit={submit}
      failure={change.error && `The address was not added: ${change.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={change.isPending && "Adding…"}>Add</Button></>}
    >
      <PickOneField label="Email address" required missing="Enter an email address." help="Another address this user signs in with." source={ADDRESSES} value={address} onChange={(next) => setAddress(next)} error={refused} />
      {answer.isError && <Note title="The current user of this address could not be checked.">The server did not respond. <Button type="button" variant="link" size="text" onClick={() => void answer.refetch()}>Try again</Button></Note>}
      {address && !refused && <Given moves={answer.data?.moves} user={user} />}
    </Sheet>
  );
}

/** What whoever has the address gets, and what the address brings. */
const Given = ({ moves, user }: { moves?: AddressAnswer["moves"]; user: UserPage }) => (
  <>
    {moves && <Moves moves={moves} user={user} />}
    <Note tone="warn" title="Anyone who signs in with this address can access everything of this user:">what they own, what is shared with them, and their personas. A notification is sent to {user.address}.</Note>
  </>
);

function Moves({ moves, user }: { moves: AddressAnswer["moves"]; user: UserPage }) {
  const items = [[moves.shares, "shared item"], [moves.view_shares, "saved view"], [moves.site_grants, "site"], [moves.addresses, "other address", "other addresses"]] as [number, string, string?][];
  const counted = listed(items.filter(([n]) => n > 0).map(([n, one, many]) => plural(n, one, many)));
  return (
    <div role="status" className="grid gap-1">
      <p>{counted ? <><b>Already shared with this address:</b> {counted}. {saying(user, "gets", "get")} access to all of it.</> : "Nothing has been shared with this address."}</p>
      {moves.directory_entry && <p>The separate user for this address is deleted. Its personas are not transferred.</p>}
    </div>
  );
}

const chosenTo = (user: UserPage) => (user.messages_chosen ? user.messages_to : "");

export function MakeMain({ user, address, onClose }: Props & { address: string }) {
  const change = useChangeAddress(user.email);
  const to = chosenTo(user);
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Set as main address?"
      description={
        <>
          <p>The portal shows <b className="wrap-anywhere">{address}</b>{to === address ? ". Messages already go there" : " and sends messages to it"}{to && to !== address && `, but messages still go to ${to}, as chosen by ${callOf(user) || "this user"}`}.</p>
          <p className="mt-2"><b className="wrap-anywhere">{user.address}</b> is kept and can still be used to sign in. Their items and shared items do not change.</p>
        </>
      }
      confirmLabel="Set as main address"
      cancelLabel="Cancel"
      busyLabel="Changing…"
      onConfirm={() => change.mutateAsync({ what: "main", address }).then(() => { toast({ text: "The main address was changed" }); onClose(); }, (e: Error) => { throw new Error(`Nothing was changed: ${e.message}.`); })}
    />
  );
}

export function RemoveAddress({ user, address, onClose }: Props & { address: string }) {
  const change = useChangeAddress(user.email);
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Remove this address?"
      description={
        <>
          <p>Anyone who signs in with <b className="wrap-anywhere">{address}</b> is no longer {callOf(user) || "this user"}. They become a separate user.</p>
          {chosenTo(user) === address && <p className="mt-2">Messages will go to {user.address} instead.</p>}
        </>
      }
      confirmLabel="Remove"
      cancelLabel="Cancel"
      destructive
      onConfirm={() => change.mutateAsync({ what: "remove", address }).then(() => { toast({ text: `${firstOf([address])} was removed` }); onClose(); }, (e: Error) => { throw new Error(`The address could not be removed: ${e.message}.`); })}
    />
  );
}
