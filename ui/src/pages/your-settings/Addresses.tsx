import { useState } from "react";

import { useAccount, useChooseNotifyTo, type Account } from "@/api/portal/hooks/account";
import { RadioField } from "@/components/ui/choice-field";
import { sayDate } from "@/lib/values";
import { Part } from "./Part";
import { afterAnswer, SaveNote, useSaves } from "./saves";

const mainOf = (a: Account) => a.primary_email || a.email;

/** Every address of the account, the main one first. */
function addressesOf(a: Account) {
  const others = a.addresses.filter((x) => x.address !== mainOf(a));
  const main = { address: mainOf(a), note: "Primary address" };
  return [main, ...others.map((x) => ({ address: x.address, note: x.added_at ? `Added by an administrator on ${sayDate(new Date(x.added_at))}` : "Added by an administrator" }))].filter((x) => x.address);
}

const aboutOf = (many: boolean) => `You can sign in with ${many ? "any of these addresses" : "this address"}. To add or remove an address, contact an administrator.`;

/** The person's addresses, and the one that emails go to (#2883). */
export function Addresses() {
  const account = useAccount();
  const all = account.data ? addressesOf(account.data) : [];
  return (
    <Part id="addresses" title="Email addresses" about={all.length > 0 && aboutOf(all.length > 1)} query={account} rows={2}>
      {(data) => {
        if (all.length > 1) return <Choice account={data} all={all} />;
        return <p className="font-semibold wrap-anywhere">{all[0]?.address ?? "This account has no email address, so you do not receive email."}</p>;
      }}
    </Part>
  );
}

function Choice({ account, all }: { account: Account; all: { address: string; note: string }[] }) {
  const choose = useChooseNotifyTo();
  const { saves, run, forget } = useSaves();
  const [wanted, setWanted] = useState<string>();
  const stored = account.notify_to || mainOf(account);
  const pick = (address: string) => {
    if (address === (wanted ?? stored)) return;
    forget(all.map((a) => a.address).filter((a) => a !== address));
    setWanted(address);
    const settled = () => setWanted((now) => (now === address ? undefined : now));
    run(address, choose.mutateAsync(address).finally(() => afterAnswer(settled)), () => stored);
  };
  return (
    <RadioField
      label="Send emails to"
      value={wanted ?? stored}
      onChange={pick}
      options={all.map((a) => ({ value: a.address, label: a.address, help: <>{a.note} <SaveNote save={saves[a.address]} /></> }))}
    />
  );
}
