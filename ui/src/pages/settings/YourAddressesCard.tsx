import { useState } from "react";
import { AtSign } from "lucide-react";
import { useAccount, useChooseNotifyTo } from "@/api/admin/hooks";
import type { Account } from "@/api/admin/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { SettingsCard } from "./panels";

// YourAddressesCard is the signed-in person's own addresses (#2883): the ones
// that sign in to their account, and which of them their notifications go to.
// Only an administrator adds or removes an address, so a person with one
// address has nothing to choose and the card says so.

export function YourAddressesCard() {
  const { data } = useAccount();
  if (!data) return null;
  return <Addresses account={data} />;
}

function Addresses({ account }: { account: Account }) {
  const all = [account.primary_email, account.email, ...account.addresses.map((a) => a.address)].filter(
    (a, i, list) => a && list.indexOf(a) === i,
  );
  const current = account.notify_to || account.primary_email;
  const [chosen, setChosen] = useState(current);
  const save = useChooseNotifyTo();
  const addedOn = (a: string) => account.addresses.find((x) => x.address === a)?.added_at;

  return (
    <SettingsCard icon={AtSign} title="Your addresses" description="Signing in through any of these opens your account.">
      <div className="space-y-4 px-4 py-4 text-sm">
        <ul className="divide-y">
          {all.map((a) => (
            <li key={a} className="flex flex-wrap items-center gap-2 py-2">
              <span className="font-mono">{a}</span>
              {a === account.primary_email && <Badge variant="secondary">Primary</Badge>}
              {addedOn(a) && (
                <span className="text-xs text-muted-foreground">
                  Added by an administrator on{" "}
                  {new Date(addedOn(a)!).toLocaleDateString(undefined, { month: "short", day: "numeric" })}
                </span>
              )}
            </li>
          ))}
        </ul>
        <p className="text-xs text-muted-foreground">Only an administrator adds or removes addresses.</p>
        {all.length > 1 && (
          <fieldset className="space-y-2">
            <legend className="font-medium">Send notifications to</legend>
            {all.map((a) => (
              <label key={a} className="flex items-center gap-2">
                <input type="radio" name="notify-to" checked={chosen === a} onChange={() => setChosen(a)} />
                <span className="font-mono">{a}</span>
              </label>
            ))}
            {save.error && (
              <Alert variant="destructive" className="py-2">
                <AlertDescription>Your choice could not be saved.</AlertDescription>
              </Alert>
            )}
            <div className="flex justify-end">
              <Button type="button" size="sm" disabled={chosen === current || save.isPending} onClick={() => save.mutate(chosen)}>
                Save
              </Button>
            </div>
          </fieldset>
        )}
      </div>
    </SettingsCard>
  );
}
