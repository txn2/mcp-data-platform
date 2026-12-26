import type { UseQueryResult } from "@tanstack/react-query";

import type { AccessCheck } from "@/api/admin/hooks/users";
import { Difference } from "@/components/patterns/Difference";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";

interface EffectProps {
  check: UseQueryResult<AccessCheck>;
  /** How many users it is for. */
  n: number;
  /** Said when one user gains and loses nothing. */
  none: string;
  /** What to say of the change itself, before what is gained. */
  children?: (effect: NonNullable<AccessCheck["effect"]>) => React.ReactNode;
}

/** What a change of access does, asked of the server that decides it. */
export function Effect({ check, n, none, children }: EffectProps) {
  const c = check.data;
  if (!c || check.isError) return <NotKnown check={check} />;
  if (c.refused) return <Note tone="warn" title="This change is not possible.">{c.refused}</Note>;
  return (
    <>
      <Catches c={c} n={n} />
      {n > 1 && <p role="status">{sayChanges(c.changes, n)}</p>}
      {c.effect && children?.(c.effect)}
      {c.effect && c.external === 0 && <Difference of={c.effect} none={none} />}
    </>
  );
}

function NotKnown({ check }: Pick<EffectProps, "check">) {
  if (check.isError) return <Note title="The effect of this change could not be checked.">The server did not respond. <Button type="button" variant="link" size="text" onClick={() => void check.refetch()}>Try again</Button></Note>;
  return check.isLoading ? <p role="status" className="text-muted-foreground">Checking the effect…</p> : null;
}

function sayChanges(changes: number, n: number) {
  if (changes === 0) return "No changes: all selected users already have it.";
  return `Changes ${sayCount(changes)} of ${sayCount(n)} users.${changes < n ? " The others already have it." : ""}`;
}

const ofThem = (count: number, n: number) => (n === 1 ? "" : ` for ${sayCount(count)} of them`);

/** What makes a change count later, not at all, or more than it seems. */
function Catches({ c, n }: { c: AccessCheck; n: number }) {
  return (
    <>
      {c.makes_administrators > 0 && <Note tone="warn" title={n === 1 ? "This makes the user an administrator." : `This makes ${sayCount(c.makes_administrators)} of them administrators.`}>Administrators can change everything in the portal, including permissions.</Note>}
      {c.external > 0 && <Note tone="warn" title={`This has no effect${ofThem(c.external, n)}.`}>External people can only have their external persona.</Note>}
      {c.no_access > 0 && <Note tone="warn" title={n === 1 ? "Access is blocked for this user." : `Access is blocked for ${sayCount(c.no_access)} of them.`}>Takes effect when access is restored.</Note>}
      {c.not_confirmed > 0 && <Note tone="warn" title={`Not in effect yet${ofThem(c.not_confirmed, n)}.`}>Takes effect when the sign-in system confirms the email address.</Note>}
      {c.not_signed_in > 0 && <p className="text-muted-foreground">{n === 1 ? "This user has not signed in yet." : `${sayCount(c.not_signed_in)} of them have not signed in yet.`} Takes effect at the first sign-in, if the sign-in system confirms the email address.</p>}
    </>
  );
}
