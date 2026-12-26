import * as React from "react";
import { Ban, Fingerprint, Pencil, RefreshCw } from "lucide-react";

import type { OAuthClient, useOAuthClient } from "@/api/admin/hooks/oauthClients";
import { useName } from "@/api/portal/hooks/names";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { ListSheet } from "@/components/ui/list-sheet";
import { Note } from "@/components/ui/say";
import { CopyId, Fact, Facts, Gap, When } from "@/components/ui/values";
import { plural, sayWhen } from "@/lib/values";
import { SOURCE, whyNotChange } from "./words";

export type ClientDoing = { what: "change" | "secret" | "revoke"; client: OAuthClient };

/** One client, whole, beside the list. */
export function ClientSheet({ item, id, off, onDo, ...sheet }: ReturnType<typeof useOAuthClient> & {
  id: string;
  /** Sign-in through clients is turned off, so nothing can be done. */
  off: boolean;
  onDo: (doing: ClientDoing) => void;
}) {
  return (
    <ListSheet {...sheet} id={id} icon={Fingerprint} title={item?.name ?? "Client"} what="This client">
      {item && (
        <>
          <Heed c={item} />
          {!off && item.state === "works" && <Ways c={item} onDo={onDo} />}
          <About c={item} off={off} />
        </>
      )}
    </ListSheet>
  );
}

function Heed({ c }: { c: OAuthClient }) {
  const by = useName(c.revoked_by) ?? c.revoked_by;
  if (c.state === "revoked") return <Note tone="warn" title={`Revoked ${sayWhen(new Date(c.revoked_at!))}${by ? ` by ${by}` : ""}.`}>Nobody can sign in through it, and it cannot be brought back. Register it again if it is needed.</Note>;
  if (c.source === "removed_configuration") return <Note tone="warn" title="It was removed from the configuration file, but it still works.">People can sign in through it until you revoke it.</Note>;
  return null;
}

function Ways({ c, onDo }: { c: OAuthClient; onDo: (doing: ClientDoing) => void }) {
  if (c.source === "configuration") return <p className="text-muted-foreground">It is set in the configuration file of the server. Change it there. To stop it, remove it there, and then revoke it here.</p>;
  const revoke = () => onDo({ what: "revoke", client: c });
  if (whyNotChange(c)) return <div><Button type="button" variant="outline" onClick={revoke}><Ban aria-hidden />Revoke…</Button></div>;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" variant="outline" onClick={() => onDo({ what: "change", client: c })}><Pencil aria-hidden />Change…</Button>
      <Button type="button" variant="outline" onClick={() => onDo({ what: "secret", client: c })}><RefreshCw aria-hidden />New secret…</Button>
      <ActionMenu label="More for this client" variant="outline" destructive={[{ id: "revoke", label: "Revoke…", icon: Ban, onSelect: revoke }]} />
    </div>
  );
}

function signedIn({ state, people }: OAuthClient, off: boolean) {
  if (state === "revoked" || people === 0) return "Nobody is signed in through it";
  return `${off ? plural(people, "person was", "people were") : plural(people, "person is", "people are")} signed in through it`;
}

function About({ c, off }: { c: OAuthClient; off: boolean }) {
  return (
    <Facts>
      <Fact label="Client ID"><CopyId id={c.client_id} what="the client ID" whole /></Fact>
      <Fact label="Redirect URIs"><Uris uris={c.redirect_uris} /></Fact>
      <Fact label="People">{signedIn(c, off)}</Fact>
      <Fact label="Last used">{c.last_used_at ? <When at={c.last_used_at} /> : <Gap kind="never" />}<span className="block text-xs text-muted-foreground">The last sign-in through it, or the last time one was renewed.</span></Fact>
      <Fact label="Added"><Added c={c} /></Fact>
    </Facts>
  );
}

function Added({ c }: { c: OAuthClient }) {
  const by = useName(c.added_by) ?? c.added_by;
  if (c.source === "portal") return <><When at={c.added_at} />{by && <> by <bdi>{by}</bdi></>}</>;
  if (c.source === "registered_itself") return <><When at={c.added_at} />. It registered itself. The name is the one that it gave.</>;
  return <>{SOURCE[c.source]}</>;
}

const FIRST = 3;
const LONG = 160;

function Uris({ uris }: { uris: string[] }) {
  const [all, setAll] = React.useState(false);
  const more = uris.length > FIRST || uris.some((u) => u.length > LONG);
  const short = (u: string) => (all || u.length <= LONG ? u : `${u.slice(0, LONG)}…`);
  return (
    <>
      <ul className="grid gap-1">{(all ? uris : uris.slice(0, FIRST)).map((u) => <li key={u}><code className="font-mono text-code break-all">{short(u)}</code></li>)}</ul>
      {more && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : `Show all of ${uris.length === 1 ? "it" : "them"}`}</Button>}
      <span className="block text-xs text-muted-foreground">People return to {uris.length === 1 ? "this address" : "one of these addresses"} after they have signed in.</span>
    </>
  );
}
