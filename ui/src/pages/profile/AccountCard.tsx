import { useState } from "react";

import { useAccount } from "@/api/portal/hooks/account";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { CopyId, Fact, Facts } from "@/components/ui/values";
import { sayNumber } from "@/lib/values";
import { shownAddress, useAuthStore, type UserProfile } from "@/stores/auth";
import { SIGNED_IN } from "./words";

const FIRST_ROLES = 8;
const BY_SESSION = { cookie: "account", apikey: "api_key" } as const;

/** Which account this is. What only helps when somebody else looks into it stays folded. */
export function AccountCard({ user, onNavigate }: { user: UserProfile; onNavigate: (path: string) => void }) {
  const account = useAccount().data;
  const method = useAuthStore((s) => s.authMethod);
  const [more, setMore] = useState(false);
  const email = shownAddress(user);
  const signedIn = account?.signed_in_with ?? (method ? BY_SESSION[method] : "unknown");
  return (
    <SectionCard title="Your account">
      <Facts>
        <Fact label="Email">
          {email || <span className="text-muted-foreground">None</span>}
          {email && <div><Button type="button" variant="link" className="px-0" onClick={() => onNavigate("/settings")}>Addresses and emails</Button></div>}
        </Fact>
        <Fact label="Signed in">{SIGNED_IN[signedIn]}</Fact>
        {user.is_admin && <Fact label="Administrator">Yes. You can change the settings of the portal.</Fact>}
      </Facts>
      <Button type="button" variant="link" className="mt-1 px-0" aria-expanded={more} onClick={() => setMore(!more)}>{more ? "Hide the details for support" : "Show the details for support"}</Button>
      {more && (
        <Facts>
          <Fact label="User ID"><CopyId id={user.user_id} what="your user ID" whole /></Fact>
          <Fact label="Roles"><Roles roles={user.roles} /></Fact>
        </Facts>
      )}
    </SectionCard>
  );
}

function Roles({ roles }: { roles: string[] }) {
  const [all, setAll] = useState(false);
  if (roles.length === 0) return <span className="text-muted-foreground">None</span>;
  return (
    <>
      <span className="font-mono text-code">{(all ? roles : roles.slice(0, FIRST_ROLES)).join(", ")}</span>
      {roles.length > FIRST_ROLES && <div><Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayNumber(roles.length)}`}</Button></div>}
    </>
  );
}
