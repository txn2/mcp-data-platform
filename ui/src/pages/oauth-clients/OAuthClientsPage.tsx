import * as React from "react";
import { Ban, Copy, Fingerprint, Pencil, Plus, RefreshCw } from "lucide-react";

import { useOAuthClient, useOAuthClients, type OAuthClient, type OAuthClientSecret } from "@/api/admin/hooks/oauthClients";
import { useListViews } from "@/api/portal/hooks/listViews";
import { useName } from "@/api/portal/hooks/names";
import { OnceSheet } from "@/components/patterns/OnceSheet";
import { Button } from "@/components/ui/button";
import { soon } from "@/lib/soon";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Count, Gap, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { EMPTY_LIST } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayWhen } from "@/lib/values";
import { ChangeClient, NewClient } from "./ClientForm";
import { NewSecret, RevokeClient } from "./ClientQuestions";
import { ClientSheet, type ClientDoing } from "./ClientSheet";
import { SOURCE, whyNotChange, whyNotRevoke } from "./words";

const VIEWS: ListView[] = [
  { id: "works", name: "Hide revoked", look: { ...EMPTY_LIST, filters: { state: ["works"] } } },
  { id: "old", name: "Not used for 30 days", look: { ...EMPTY_LIST, filters: { state: ["works"], last_used: ["90d", "older", "never"] } } },
];

type Doing = ClientDoing | { what: "register" } | { what: "made"; made: OAuthClientSecret; again: boolean };

const Small = ({ children }: { children: React.ReactNode }) => <span className="block truncate text-xs text-muted-foreground">{children}</span>;
const By = ({ email }: { email: string }) => <Small>{useName(email) ?? email}</Small>;

function Added({ c }: { c: OAuthClient }) {
  if (c.state === "revoked") return <span className="block"><Status word="Revoked" tone="off" /><Small><When at={c.revoked_at!} /></Small></span>;
  if (c.source === "configuration") return <>{SOURCE.configuration}</>;
  if (c.source === "removed_configuration") return <span className="block">Removed from the file<Small>Still active</Small></span>;
  if (c.source === "registered_itself") return <span className="block">{SOURCE.registered_itself}<Small><When at={c.added_at} /></Small></span>;
  return <span className="block"><When at={c.added_at} />{c.added_by && <By email={c.added_by} />}</span>;
}

const addedText = (c: OAuthClient) => {
  if (c.state === "revoked") return `Revoked ${sayWhen(new Date(c.revoked_at!))}`;
  return c.source === "portal" ? `Added ${sayWhen(new Date(c.added_at))}` : SOURCE[c.source];
};

const Uris = ({ c }: { c: OAuthClient }) => <span className="block min-w-0"><code className="block truncate font-mono text-code">{c.redirect_uris[0]}</code>{c.redirect_uris.length > 1 && <Small>and {c.redirect_uris.length - 1} more</Small>}</span>;
const lastText = (c: OAuthClient) => (c.last_used_at ? `Used ${sayWhen(new Date(c.last_used_at))}` : "Never used");

/** On a phone, what a row says under the name. */
function lineOf(c: OAuthClient) {
  if (c.state === "revoked") return [addedText(c)];
  return [addedText(c), c.people ? `${plural(c.people, "person", "people")} signed in` : "No sign-ins", lastText(c)];
}

/** The programs through which people sign in (#3487). */
export function OAuthClientsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const list = useOAuthClients(state);
  const one = useOAuthClient(state, open, list);
  const views = useListViews("oauth-clients", VIEWS);
  const [doing, setDoing] = React.useState<Doing | null>(null);
  const off = list.query.data?.enabled === false;

  const columns: ListColumn<OAuthClient>[] = [
    { id: "added", label: "Added", text: addedText, cell: (c) => <Added c={c} />, width: 170, order: "time" },
    { id: "people", label: "Signed-in people", text: (c) => String(c.people), cell: (c) => (c.people && !off ? <Count n={c.people} /> : <Gap kind="none">None</Gap>), width: 135, order: "amount" },
    { id: "last", label: "Last used", text: lastText, cell: (c) => (c.last_used_at ? <When at={c.last_used_at} /> : <Gap kind="never" />), width: 110, order: "time" },
    { id: "uris", label: "Redirect URIs", text: (c) => c.redirect_uris[0] ?? "", cell: (c) => <Uris c={c} />, width: 260 },
  ];
  const rowOf = (c: OAuthClient): ListRow => {
    const act = (what: ClientDoing["what"]) => () => setDoing({ what, client: c });
    const can = !off && c.state === "works";
    return {
      id: c.client_id,
      name: c.name,
      href: open.href(c.client_id),
      onOpen: () => open.onOpen(c.client_id),
      under: c.client_id,
      line: lineOf(c),
      actions: [
        [{ id: "copy", label: "Copy the client ID", icon: Copy, onSelect: () => copyText(c.client_id, "The client ID") }],
        can ? [{ id: "change", label: "Edit…", icon: Pencil, reason: whyNotChange(c), onSelect: act("change") }, { id: "secret", label: "Replace secret…", icon: RefreshCw, reason: whyNotChange(c), onSelect: act("secret") }] : [],
      ],
      destructive: can ? [{ id: "revoke", label: "Revoke…", icon: Ban, reason: whyNotRevoke(c), onSelect: act("revoke") }] : [],
    };
  };

  return (
    <>
      <ListPage
        {...list}
        title="OAuth clients"
        nouns={["client", "clients"]}
        icon={Fingerprint}
        intro={<>Programs that sign people in to this platform, such as AI assistants. Programs that support automatic registration appear here when someone connects them.{!off && " If a program asks for a client ID and a secret, register it here."}</>}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        wraps
        columns={columns}
        rowOf={rowOf}
        open={open.id}
        filters={[
          { id: "state", label: "Status", options: list.choices("state") },
          { id: "source", label: "Added by", options: list.choices("source") },
          { id: "last_used", label: "Last used", options: list.choices("last_used") },
        ]}
        searchLabel="Search by name, client ID or address"
        views={views}
        action={!off && <Button type="button" className={soon(list.query.data)} onClick={() => setDoing({ what: "register" })}><Plus aria-hidden />Register client</Button>}
        notes={off && <Note tone="warn" title="Sign-in with OAuth clients is turned off.">People cannot sign in with these programs. To turn it on, set <code className="font-mono text-code">oauth.enabled</code> in the configuration file of the server.</Note>}
        emptyTitle="No OAuth clients yet"
        empty="Clients appear here when you register one or when a program registers itself."
      />
      {open.id && <ClientSheet {...one} id={open.id} off={off} onDo={setDoing} />}
      {doing && <DoingWindow doing={doing} onDo={setDoing} />}
    </>
  );
}

function DoingWindow({ doing, onDo }: { doing: Doing; onDo: (doing: Doing | null) => void }) {
  const close = () => onDo(null);
  const made = (again: boolean) => (m: OAuthClientSecret) => onDo({ what: "made", made: m, again });
  switch (doing.what) {
    case "register": return <NewClient onClose={close} onMade={made(false)} />;
    case "change": return <ChangeClient client={doing.client} onClose={close} />;
    case "secret": return <NewSecret client={doing.client} onClose={close} onMade={made(true)} />;
    case "revoke": return <RevokeClient client={doing.client} onClose={close} />;
    case "made": return (
      <OnceSheet
        title={doing.again ? "New client secret" : "Client registered"}
        about={doing.made.name}
        what="the client secret"
        values={[{ label: "Client ID", value: doing.made.client_id }, { label: "Client secret", value: doing.made.client_secret }]}
        warning={doing.again ? "The old secret no longer works, and the new secret cannot be shown again. If you lose it, you have to create another one." : "The secret cannot be shown again. If you lose it, you have to create a new one."}
        onClose={close}
      >
        <p className="text-muted-foreground">Enter both values in the program, where you connect it to this platform.</p>
      </OnceSheet>
    );
  }
}
