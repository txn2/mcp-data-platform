import { useState } from "react";
import { Plus } from "lucide-react";

import { ApiError } from "@/api/portal/client";
import { useConfirmMyAPIKey, useMyAPIKeys, useRevokeMyAPIKey, type MyAPIKey, type MyAPIKeyCreated } from "@/api/portal/hooks/apiKeys";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { OnceSheet } from "@/components/patterns/OnceSheet";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { hasOwnBox, nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { sayDate, sayNumber, sayWhen } from "@/lib/values";
import { MakeKey } from "./MakeKey";
import { goToPart, Part } from "./Part";

/** The most one person can have. */
const MOST = 25;
const FIRST = 6;
const FIRST_ROLES = 3;
const PART = "keys";

const statusOf = (error: unknown) => (error instanceof ApiError ? error.status : 0);

/** The person's own API keys (#1759, #3433). */
export function Keys() {
  const keys = useMyAPIKeys();
  const refused = keys.data ? 0 : statusOf(keys.error);
  if (refused === 403) return <Closed title="You are signed in with an API key.">A key cannot see, make or revoke keys. Sign in to the portal without a key to do that.</Closed>;
  if (refused === 404) return <Closed>This portal cannot store keys. An administrator can tell you more.</Closed>;
  return <Own query={keys} count={keys.data?.keys.length ?? 0} />;
}

function Closed({ title, children }: { title?: string; children: string }) {
  return (
    <Part id={PART} title="API keys" query={{ data: true, isPending: false, refetch: () => undefined }} rows={1}>
      {() => <p>{title && <b>{title}</b>} {children}</p>}
    </Part>
  );
}

const about = (
  <>
    For a program that cannot sign in by itself. <b>Whoever has a key that you made can do what you can do here,</b> except for making and revoking keys. Give each program its own key, and do not share keys.
  </>
);

function Own({ query, count }: { query: ReturnType<typeof useMyAPIKeys>; count: number }) {
  const [making, setMaking] = useState(false);
  const [made, setMade] = useState<MyAPIKeyCreated>();
  const [ending, setEnding] = useState<MyAPIKey>();
  const [mine, setMine] = useState<MyAPIKey>();
  const full = count >= MOST;
  const make = <Button type="button" variant="outline" reason={full ? `You have ${MOST} keys, the most that one person can have.` : undefined} onClick={() => setMaking(true)}><Plus aria-hidden />Make a key…</Button>;
  return (
    <>
      <Part id={PART} title={<>API keys{count > 0 && <span className="ml-1.5 text-sm font-normal text-muted-foreground">{sayNumber(count)}</span>}</>} about={about} action={query.data && make} query={query} rows={3}>
        {({ keys }) => (
          <>
            {full && <p className="text-muted-foreground">You have {MOST} keys, the most that one person can have. Revoke one to make another.</p>}
            {keys.length > 0 ? <List keys={keys} onEnd={setEnding} onConfirm={setMine} /> : <p className="text-muted-foreground">You have no keys.</p>}
          </>
        )}
      </Part>
      {making && <MakeKey onClose={() => setMaking(false)} onMade={(key) => { setMaking(false); setMade(key); }} />}
      {made && <NewKey made={made} onClose={() => setMade(undefined)} />}
      {mine && <ConfirmKey of={mine} onClose={() => setMine(undefined)} />}
      {ending && <EndKey of={ending} onClose={() => setEnding(undefined)} />}
    </>
  );
}

interface Asks {
  onEnd: (key: MyAPIKey) => void;
  onConfirm: (key: MyAPIKey) => void;
}

function List({ keys: given, ...asks }: Asks & { keys: MyAPIKey[] }) {
  const [all, setAll] = useState(false);
  // Those that wait for the person come first, so that none is behind "Show all".
  const keys = [...given.filter((k) => k.unconfirmed), ...given.filter((k) => !k.unconfirmed)];
  return (
    <div>
      <ul className="grid divide-y border-t">
        {(all ? keys : keys.slice(0, FIRST)).map((k) => <KeyLine key={k.name} of={k} {...asks} />)}
      </ul>
      {keys.length > FIRST && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayNumber(keys.length)}`}</Button>}
    </div>
  );
}

function madeText({ made_by_admin, made_at }: MyAPIKey) {
  const how = made_by_admin ? "Made for you by an administrator" : "Made";
  if (made_at) return `${how} on ${sayDate(new Date(made_at))}.`;
  return made_by_admin ? `${how}.` : "";
}

function usedText({ last_used_at, use_known_since }: MyAPIKey) {
  if (last_used_at) return `Last used ${sayWhen(new Date(last_used_at))}.`;
  return use_known_since ? `Not used since ${sayDate(new Date(use_known_since))}.` : "Never used.";
}

function End({ of }: { of: MyAPIKey }) {
  if (!of.expires_at) return <>No end</>;
  const day = sayDate(new Date(of.expires_at));
  return of.expired ? <Status tone="bad" word={`Ended on ${day}`} /> : <>Until {day}</>;
}

/** What takes a key away is called. One that never worked is not revoked. */
function endWord(k: MyAPIKey): keyof typeof DONE {
  if (k.expired) return "Remove";
  return k.unconfirmed ? "Delete" : "Revoke";
}

function KeyLine({ of, onEnd, onConfirm }: Asks & { of: MyAPIKey }) {
  const inFile = of.set_in === "file";
  const act = endWord(of);
  const waits = of.unconfirmed && !of.expired;
  return (
    <li className="flex items-start justify-between gap-3 py-2.5">
      <div className="grid min-w-0 text-xs text-muted-foreground wrap-anywhere">
        <b className="text-sm text-foreground">{of.name}</b>
        <span>{madeText(of)} {usedText(of)} <End of={of} /></span>
        {of.own_roles && <Roles roles={of.roles} />}
        {waits && (
          <Note tone="warn" className="mt-1.5 text-sm text-foreground" title="This key does not work until you confirm it.">
            It was made while your address was not verified. Confirm it only if you made it, and delete it otherwise.
            <div className="mt-2"><Button type="button" variant="outline" aria-label={`Confirm ${of.name}`} onClick={() => onConfirm(of)}>Confirm…</Button></div>
          </Note>
        )}
        {inFile && <span>Set in the configuration file. Only someone who installs this platform can change it.</span>}
      </div>
      {!inFile && <Button type="button" variant="link" className="shrink-0 px-1" aria-label={`${act} ${of.name}`} onClick={() => onEnd(of)}>{act}…</Button>}
    </li>
  );
}

function Roles({ roles }: { roles: string[] }) {
  const [all, setAll] = useState(false);
  return (
    <span>
      The administrator chose what it can do. {roles.length === 1 ? "Role" : "Roles"}: {(all ? roles : roles.slice(0, FIRST_ROLES)).join(", ") || "none"}
      {roles.length > FIRST_ROLES && <Button type="button" variant="link" size="xs" className="ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayNumber(roles.length)}`}</Button>}
    </span>
  );
}

function NewKey({ made, onClose }: { made: MyAPIKeyCreated; onClose: () => void }) {
  return (
    <OnceSheet
      title="Your new key"
      about={`“${made.name}”`}
      what="the key"
      values={[{ label: "Key", value: made.key }]}
      warning="It cannot be shown again. You would have to make a new one."
      onClose={onClose}
    >
      <p>Paste it into the program that needs it.</p>
      <p className="text-muted-foreground">{made.expires_at ? `It works until ${sayDate(new Date(made.expires_at))}.` : "It works until you revoke it."}</p>
    </OnceSheet>
  );
}

function effectOf(k: MyAPIKey) {
  if (k.expired) return "It does not work any more. It only goes away from this list.";
  if (k.unconfirmed) return "It does not work now, so nothing stops working. This cannot be undone.";
  const used = k.last_used_at ? `It was last used ${sayWhen(new Date(k.last_used_at))}.` : usedText(k).replace(/^Never/, "It was never").replace(/^Not/, "It was not");
  return `The program that uses it stops working at once. ${used} This cannot be undone.`;
}

const DONE = { Remove: "removed", Delete: "deleted", Revoke: "revoked" };

function ConfirmKey({ of, onClose }: { of: MyAPIKey; onClose: () => void }) {
  const confirm = useConfirmMyAPIKey();
  const name = nameInTitle(of.name, "key");
  const run = () => confirm.mutateAsync(of.name).then(
    () => {
      onClose();
      toast({ text: `The key ${name} works now` });
      // The button it was asked from is gone.
      requestAnimationFrame(() => goToPart(PART));
    },
    (e: Error) => { throw new Error(`The key was not confirmed: ${e.message}`); },
  );
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={`Did you make the key ${name}?`}
      name={of.name}
      description="Whoever has the key can then do what you can do here. If you did not make it, close this and delete it."
      confirmLabel="I made it, confirm it"
      busyLabel="Saving…"
      onConfirm={run}
    />
  );
}

function EndKey({ of, onClose }: { of: MyAPIKey; onClose: () => void }) {
  const revoke = useRevokeMyAPIKey();
  const act = endWord(of);
  const end = () => revoke.mutateAsync(of.name).then(() => {
    onClose();
    toast({ text: `“${of.name}” is ${DONE[act]}` });
    // The line it was asked from is gone.
    requestAnimationFrame(() => goToPart(PART));
  });
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={`${act} ${hasOwnBox(of.name) ? "this key" : `the key ${nameInTitle(of.name, "key")}`}?`}
      name={of.name}
      description={effectOf(of)}
      confirmLabel={act === "Revoke" ? "Revoke the key" : act}
      destructive
      onConfirm={end}
    />
  );
}
