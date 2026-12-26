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
  if (c.refused) return <Note tone="warn" title="This cannot be done.">{c.refused}</Note>;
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
  if (check.isError) return <Note title="What this changes is not known.">The server did not answer. <Button type="button" variant="link" size="text" onClick={() => void check.refetch()}>Try again</Button></Note>;
  return check.isLoading ? <p role="status" className="text-muted-foreground">Working out what changes…</p> : null;
}

function sayChanges(changes: number, n: number) {
  if (changes === 0) return "Nothing changes: they all have it already.";
  return `Changes ${sayCount(changes)} of ${sayCount(n)} users.${changes < n ? " The others have it already." : ""}`;
}

const ofThem = (count: number, n: number) => (n === 1 ? "" : ` for ${sayCount(count)} of them`);

/** What makes a change count later, not at all, or more than it seems. */
function Catches({ c, n }: { c: AccessCheck; n: number }) {
  return (
    <>
      {c.makes_administrators > 0 && <Note tone="warn" title={n === 1 ? "It makes them an administrator." : `It makes ${sayCount(c.makes_administrators)} of them administrators.`}>Administrators can change everything here, also who can do what.</Note>}
      {c.external > 0 && <Note tone="warn" title={`It has no effect${ofThem(c.external, n)}.`}>External people have only their external persona.</Note>}
      {c.no_access > 0 && <Note tone="warn" title={n === 1 ? "They have No access." : `${sayCount(c.no_access)} of them have No access.`}>It counts when that is cleared.</Note>}
      {c.not_confirmed > 0 && <Note tone="warn" title={`It does not count yet${ofThem(c.not_confirmed, n)}.`}>The sign-in system does not confirm the email address. It counts when it does.</Note>}
      {c.not_signed_in > 0 && <p className="text-muted-foreground">{n === 1 ? "They have not signed in yet." : `${sayCount(c.not_signed_in)} of them have not signed in yet.`} It counts from the first sign-in, if the sign-in system confirms the email address.</p>}
    </>
  );
}
