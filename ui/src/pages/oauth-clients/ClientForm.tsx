import * as React from "react";
import { Plus, X } from "lucide-react";

import { readClient, useChangeClient, useRegisterClient, type OAuthClient, type OAuthClientInput, type OAuthClientSecret } from "@/api/admin/hooks/oauthClients";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button, IconButton } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { wrongUri } from "./words";

const MOST = 10;

interface Draft {
  name: string;
  uris: string[];
}

const draftOf = (c: OAuthClient): Draft => ({ name: c.name, uris: c.redirect_uris });
const inputOf = (d: Draft): OAuthClientInput => ({ name: d.name.trim(), redirect_uris: [...new Set(d.uris.map((u) => u.trim()).filter(Boolean))] });
const EMPTY: Draft = { name: "", uris: [""] };

/** Registers a program that asks for a client ID and a secret. */
export function NewClient({ onClose, onMade }: { onClose: () => void; onMade: (made: OAuthClientSecret) => void }) {
  const [d, setD] = React.useState(EMPTY);
  const register = useRegisterClient();
  return (
    <Sheet
      open
      title="Register a client"
      onClose={onClose}
      dirty={d !== EMPTY}
      busy={register.isPending}
      onSubmit={() => register.mutate(inputOf(d), { onSuccess: onMade })}
      failure={register.error && `The client was not registered: ${register.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={register.isPending && "Registering…"}>{register.isError ? "Try again" : "Register"}</Button></>}
    >
      <Fields d={d} onChange={setD} />
    </Sheet>
  );
}

const same = (a: OAuthClientInput, c: OAuthClient) => a.name === c.name && a.redirect_uris.join("\n") === c.redirect_uris.join("\n");

/** Changes the name and the addresses. The ID and the secret stay. */
export function ChangeClient({ client, onClose }: { client: OAuthClient; onClose: () => void }) {
  const [d, setD] = React.useState(() => draftOf(client));
  const change = useChangeClient();
  const first = useSavedFirst({
    start: client,
    read: () => readClient(client.client_id),
    differ: (was, now) => [
      ...(was.name === now.name ? [] : [{ label: "Name", theirs: now.name }]),
      ...(was.redirect_uris.join() === now.redirect_uris.join() ? [] : [{ label: "Redirect URIs", theirs: now.redirect_uris.join(", ") }]),
    ],
    onTheirs: (theirs) => setD(draftOf(theirs)),
  });
  const input = inputOf(d);
  const dirty = !same(input, first.based);
  const save = () => {
    if (!dirty) return onClose();
    return change.mutate({ client: first.based, ...input }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && change.reset()) });
  };
  return (
    <Sheet
      open
      title="Change the client"
      onClose={onClose}
      dirty={dirty}
      busy={change.isPending}
      onSubmit={save}
      failure={first.note ?? (change.error && `The client was not changed: ${change.error.message}`)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={first.note ? "Choose first which values to keep." : undefined} busy={change.isPending && "Saving…"}>Save</Button></>}
    >
      <Fields d={d} onChange={setD} />
      <GoesAway gone={client.redirect_uris.filter((u) => !input.redirect_uris.includes(u))} />
    </Sheet>
  );
}

function GoesAway({ gone }: { gone: string[] }) {
  if (gone.length === 0) return null;
  const one = gone.length === 1;
  return <Note tone="warn" title={one ? "One address goes away." : `${gone.length} addresses go away.`}>New sign-ins that return to {one ? "it" : "them"} are refused. Who is signed in stays signed in.</Note>;
}

function Fields({ d, onChange }: { d: Draft; onChange: (d: Draft) => void }) {
  return (
    <>
      <TextField label="Name" required max={100} example="Report builder" help="The name that you know the program by." value={d.name} onChange={(name) => onChange({ ...d, name })} />
      <Addresses uris={d.uris} onChange={(uris) => onChange({ ...d, uris })} />
    </>
  );
}

function Addresses({ uris, onChange }: { uris: string[]; onChange: (uris: string[]) => void }) {
  const box = React.useRef<HTMLFieldSetElement>(null);
  /** The cursor goes on in one of the boxes, never away from the form. */
  const goTo = (i: number) => requestAnimationFrame(() => box.current?.querySelectorAll("input")[i]?.focus());
  const set = (i: number, value: string) => onChange(uris.map((u, n) => (n === i ? value : u)));
  const add = () => {
    onChange([...uris, ""]);
    goTo(uris.length);
  };
  const remove = (i: number) => {
    onChange(uris.filter((_, n) => n !== i));
    goTo(Math.max(0, i - 1));
  };
  const check = (i: number) => (uri: string) => {
    if (uris.findIndex((u) => u.trim() === uri.trim()) < i) return "This address is there already.";
    const wrong = wrongUri(uri);
    return wrong && `Redirect URI ${i + 1} ${wrong}`;
  };
  return (
    <fieldset ref={box} className="grid min-w-0 gap-3">
      <legend className="font-semibold">Redirect URIs</legend>
      <p className="text-muted-foreground">The addresses that people return to after they have signed in. The program shows them. Paste each one exactly as it stands there: one different letter or another port, and the sign-in is refused. A program on a computer can have an address such as cursor://example/callback. Up to {MOST}.</p>
      {uris.map((uri, i) => (
        <div key={i} className="flex min-w-0 items-start gap-1.5">
          <TextField className="min-w-0 flex-1" label={`Redirect URI ${i + 1}`} required={i === 0} code missing="Paste at least one address." max={2000} example="https://app.example.com/callback" value={uri} onChange={(v) => set(i, v)} check={check(i)} />
          {uris.length > 1 && <IconButton label={`Remove redirect URI ${i + 1}`} className="mt-6" onClick={() => remove(i)}><X /></IconButton>}
        </div>
      ))}
      {uris.length < MOST && <Button type="button" variant="outline" className="justify-self-start" onClick={add}><Plus aria-hidden />Add another</Button>}
    </fieldset>
  );
}
