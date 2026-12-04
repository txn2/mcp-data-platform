import { useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import { useAddAddress, useAddressCheck } from "@/api/admin/hooks";
import type { AddressCheck, AliasMoves, PersonDetail } from "@/api/admin/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { displayName, shortName } from "./peopleText";
import { sentence, Shell } from "./PersonDialogs";

const CHECK_WAIT_MS = 400;
const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

// AddAddressDialog adds an address that signs in as a person (#2883). An
// alias is an address the person already receives things at, so before the
// administrator confirms it shows what is addressed to the address and will
// follow the person, or why the address can't be added (#2894).
export function AddAddressDialog({ person, onClose }: { person: PersonDetail; onClose: () => void }) {
  const [address, setAddress] = useState("");
  const { typed, current, checking, error } = useCheckedAddress(person.email, address);
  const add = useAddAddress();
  const name = shortName(person);
  const blocked = !current || !!current.refused || add.isPending;
  return (
    <Shell
      title={`Add an address for ${displayName(person)}`}
      onClose={onClose}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" disabled={blocked} onClick={() => add.mutate({ email: person.email, address: typed }, { onSuccess: onClose })}>
            {add.isPending ? "Adding..." : "Add address"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="add-address">Address</Label>
        <Input id="add-address" type="email" value={address} aria-invalid={!!current?.refused} onChange={(e) => setAddress(e.target.value)} />
      </div>
      <CheckState checking={checking} error={error ?? add.error?.message} />
      <Outcome check={current} name={name} />
      {!current?.refused && <SignsIn person={person} name={name} />}
    </Shell>
  );
}

/**
 * useCheckedAddress checks the typed address once typing pauses: current is
 * the answer for what is typed now, checking while it is awaited.
 */
function useCheckedAddress(email: string, address: string) {
  const [checked, setChecked] = useState("");
  useEffect(() => {
    const t = setTimeout(() => setChecked(normalized(address)), CHECK_WAIT_MS);
    return () => clearTimeout(t);
  }, [address]);
  const check = useAddressCheck(email, checked);
  const typed = address.trim().toLowerCase();
  const current = check.data?.address === typed && checked === typed ? check.data : undefined;
  const failed = check.error && checked === typed ? check.error.message : undefined;
  return { typed, current, checking: ADDRESS.test(typed) && !current && !failed, error: failed };
}

/** normalized is the typed address when it reads as one, else "". */
function normalized(address: string): string {
  const typed = address.trim().toLowerCase();
  return ADDRESS.test(typed) ? typed : "";
}

function CheckState({ checking, error }: { checking: boolean; error?: string }) {
  if (error) return <p className="text-sm text-destructive">{sentence(error)}</p>;
  if (!checking) return null;
  return (
    <p className="flex items-center gap-2 text-sm text-muted-foreground" data-testid="address-checking">
      <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden />
      Checking what is addressed to this address…
    </p>
  );
}

function Outcome({ check, name }: { check?: AddressCheck; name: string }) {
  if (!check) return null;
  return check.refused ? <Refused check={check} /> : <Moves moves={check.moves} name={name} />;
}

/** moveLines is what follows the person when the address becomes theirs, one line each. */
export function moveLines(m: AliasMoves, name: string): string[] {
  const n = (count: number, one: string, many: string) => `${count} ${count === 1 ? one : many}`;
  const lines: string[] = [];
  if (m.shares > 0) lines.push(`${n(m.shares, "item", "items")} shared to this address`);
  if (m.view_shares > 0) lines.push(`${n(m.view_shares, "saved view", "saved views")} shared to this address`);
  if (m.site_grants > 0) lines.push(`${n(m.site_grants, "site", "sites")} shared to this address`);
  if (m.addresses > 0) lines.push(`${n(m.addresses, "other address", "other addresses")} the Users entry held`);
  if (m.directory_entry) {
    lines.push(`The Users entry for this address, which never signed in, is removed. Its assigned personas are not carried over; ${name} keeps their own.`);
  }
  return lines;
}

function Moves({ moves, name }: { moves: AliasMoves; name: string }) {
  const lines = moveLines(moves, name);
  if (lines.length === 0) {
    return (
      <p className="text-sm text-muted-foreground" data-testid="address-moves">
        Nothing has been shared to this address yet.
      </p>
    );
  }
  return (
    <Alert data-testid="address-moves">
      <AlertTitle>Moves to {name} when added</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-1 pl-4">
          {lines.map((l) => (
            <li key={l}>{l}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  );
}

/** refusedText is why an address can't be added, in the dialog's words. */
export function refusedText(check: AddressCheck): string {
  const found = check.refused?.alias;
  if (found?.held_by) return `It already signs in as ${found.held_by}. Remove it from them first.`;
  if (found?.signed_in) {
    const when = found.last_seen_at ? ` on ${new Date(found.last_seen_at).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" })}` : "";
    return `Someone signed in with it${when}, so it is a person of its own. Two people who have signed in are never combined.`;
  }
  return sentence(check.refused?.detail ?? "");
}

function Refused({ check }: { check: AddressCheck }) {
  const signedIn = check.refused?.alias?.signed_in && !check.refused.alias.held_by;
  return (
    <>
      <Alert variant="destructive" role="alert" data-testid="address-refused">
        <AlertTitle>This address can't be added</AlertTitle>
        <AlertDescription>{refusedText(check)}</AlertDescription>
      </Alert>
      {signedIn && (
        <p className="text-sm text-muted-foreground">
          Open{" "}
          <a className="text-primary underline-offset-4 hover:underline" href={`/portal/admin/users/${encodeURIComponent(check.address)}`}>
            {check.address}
          </a>{" "}
          in Users to see who it is.
        </p>
      )}
    </>
  );
}

function SignsIn({ person, name }: { person: PersonDetail; name: string }) {
  return (
    <Alert variant="warning">
      <AlertTitle>This address signs in as {name}</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-1 pl-4">
          <li>Whoever controls this address reaches {name}'s whole account: what {name} owns, what is shared with them and every persona they hold.</li>
          <li>It is matched only when the identity provider says it is verified.</li>
          <li>
            {name} is emailed at {person.primary_email}, their primary address, when it is added.
          </li>
        </ul>
      </AlertDescription>
    </Alert>
  );
}
