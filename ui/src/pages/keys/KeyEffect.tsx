import { useKeyPreview, type ApiKey, type KeyAccess, type KeyWishes } from "@/api/admin/hooks/apiKeys";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { listed, nameOf, sayUse } from "@/lib/peopleWords";

const names = (a: KeyAccess) => listed(a.personas.map((p) => p.display_name));

/** Why the key would be able to use nothing. */
function Useless({ access, owner, follows }: { access: KeyAccess; owner?: ApiKey["owner"]; follows: boolean }) {
  if (owner?.no_access) return <Note tone="warn" title={`${nameOf(owner)} has No access.`}>The key is refused until that is cleared.</Note>;
  if (access.nothing === "external_persona") return <Note tone="warn" title={`${names(access)} is for external people and has no tools.`}>The key could use nothing.</Note>;
  if (owner && follows) return <Note tone="warn" title={`${nameOf(owner)} has no persona.`}>The key can use nothing until they get one.</Note>;
  return <Note tone="warn" title="No persona has one of these roles.">The key would sign in, but could use nothing.</Note>;
}

const sayAccess = (a: KeyAccess) => (a.nothing ? "nothing." : `${names(a)}. ${sayUse(a)}.`);

/** What a key could do as it is filled in, asked of the server that decides it. */
export function KeyEffect({ ask, now }: { ask: Pick<KeyWishes, "owner" | "persona" | "roles">; /** What it can do as it is, of a key that is there. */ now?: KeyAccess }) {
  const { data, isError, refetch } = useKeyPreview(ask);
  if (isError) return <Note title="What the key could do is not known.">The server did not answer. <Button type="button" variant="link" size="text" onClick={() => void refetch()}>Try again</Button></Note>;
  if (!data) return null;
  const { access, owner } = data;
  if (access.nothing || owner?.no_access) return <Useless access={access} owner={owner} follows={!ask.roles?.length} />;
  return <WhatItGets access={access} now={now} />;
}

function WhatItGets({ access, now }: { access: KeyAccess; now?: KeyAccess }) {
  const after = sayAccess(access);
  const before = now ? sayAccess(now) : after;
  return (
    <>
      {access.administrator && !now?.administrator && <Note tone="warn" title="It can do everything here,">also make other keys and change who can do what.</Note>}
      <Note><span role="status"><b>Persona: {after}</b>{before !== after && <span className="block">Until now: {before}</span>}</span></Note>
    </>
  );
}
