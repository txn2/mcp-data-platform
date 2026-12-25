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
  placeholder: "Type an email address",
  search: async (text, signal) => {
    const { users, total } = await searchNeverSignedIn(text, signal);
    return { items: users.map((u) => ({ id: u.address.toLowerCase(), name: u.address, detail: u.first_name || u.last_name ? `${nameOf(u)}, never signed in` : "Never signed in", icon: Mail })), total };
  },
  accept: (text) => addressItem(text, "Nobody has signed in with it"),
  hint: "Those listed were added and have never signed in",
  oneWord: true,
};

function refusal({ refused }: AddressAnswer): string {
  const alias = refused?.alias;
  if (alias?.held_by) return `It belongs to ${alias.held_by}. Remove it there first.`;
  if (alias?.signed_in) return `Someone signs in with it${alias.last_seen_at ? `, last ${sayWhen(new Date(alias.last_seen_at))}` : ""}. Two users cannot be joined.`;
  return refused ? `${refused.detail.charAt(0).toUpperCase()}${refused.detail.slice(1)}.` : "";
}

/** Another address that somebody signs in with. Whoever has it has everything of this user. */
export function AddAddress({ user, onClose }: Props) {
  const [address, setAddress] = React.useState<string | null>(null);
  const answer = useAddressAnswer(user.email, address ?? "");
  const change = useChangeAddress(user.email);
  const refused = answer.data ? refusal(answer.data) : "";
  const submit = () => {
    if (!address || refused) return;
    change.mutate({ what: "add", address }, { onSuccess: () => { toast({ text: `The address is added. ${nameOf(user)} can sign in with it.` }); onClose(); } });
  };
  return (
    <Sheet
      open
      kind="small"
      title="Add an email address"
      about={nameOf(user)}
      onClose={onClose}
      dirty={address !== null}
      busy={change.isPending}
      onSubmit={submit}
      failure={change.error && `The address was not added: ${change.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={change.isPending && "Adding…"}>Add</Button></>}
    >
      <PickOneField label="Email address" required missing="Type an email address." help="Another one that this person signs in with." source={ADDRESSES} value={address} onChange={(next) => setAddress(next)} error={refused} />
      {answer.isError && <Note title="Who has this address is not known.">The server did not answer. <Button type="button" variant="link" size="text" onClick={() => void answer.refetch()}>Try again</Button></Note>}
      {address && !refused && <Given moves={answer.data?.moves} user={user} />}
    </Sheet>
  );
}

/** What whoever has the address gets, and what the address brings. */
const Given = ({ moves, user }: { moves?: AddressAnswer["moves"]; user: UserPage }) => (
  <>
    {moves && <Moves moves={moves} user={user} />}
    <Note tone="warn" title="Whoever signs in with it has everything of this user:">what they own, what is shared with them, and their personas. {saying(user, "is", "are")} told by email at {user.address}.</Note>
  </>
);

function Moves({ moves, user }: { moves: AddressAnswer["moves"]; user: UserPage }) {
  const items = [[moves.shares, "shared item"], [moves.view_shares, "saved view"], [moves.site_grants, "site"], [moves.addresses, "other address", "other addresses"]] as [number, string, string?][];
  const counted = listed(items.filter(([n]) => n > 0).map(([n, one, many]) => plural(n, one, many)));
  return (
    <div role="status" className="grid gap-1">
      <p>{counted ? <><b>Shared with this address until now:</b> {counted}. {saying(user, "gets", "get")} all of it.</> : "Nothing was shared with this address until now."}</p>
      {moves.directory_entry && <p>The user that was added for this address is deleted. Personas added for it are not taken over.</p>}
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
      title="Make it the main address?"
      description={
        <>
          <p>The portal shows <b className="wrap-anywhere">{address}</b>{to === address ? ". Messages go there already" : " and writes to it"}{to && to !== address && `, but messages still go to ${to}, which ${callOf(user) || "this user"} chose`}.</p>
          <p className="mt-2"><b className="wrap-anywhere">{user.address}</b> stays, and they can still sign in with it. What they own and what is shared with them does not change.</p>
        </>
      }
      confirmLabel="Make it the main address"
      cancelLabel="Leave it"
      busyLabel="Changing…"
      onConfirm={() => change.mutateAsync({ what: "main", address }).then(() => { toast({ text: "The main address is changed" }); onClose(); }, (e: Error) => { throw new Error(`Nothing was changed: ${e.message}.`); })}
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
          <p>Whoever signs in with <b className="wrap-anywhere">{address}</b> is no longer {callOf(user) || "this user"}. They become a user of their own.</p>
          {chosenTo(user) === address && <p className="mt-2">Messages went to it. They go to {user.address} from now on.</p>}
        </>
      }
      confirmLabel="Remove"
      cancelLabel="Keep it"
      destructive
      onConfirm={() => change.mutateAsync({ what: "remove", address }).then(() => { toast({ text: `${firstOf([address])} is removed` }); onClose(); }, (e: Error) => { throw new Error(`The address was not removed: ${e.message}.`); })}
    />
  );
}
