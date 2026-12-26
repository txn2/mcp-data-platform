import * as React from "react";

import { useAddUsers, useKnownAddresses, type AccessUser, type KnownAddresses, type NewUser } from "@/api/admin/hooks/users";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { parseEmailAddress } from "@/lib/emailAddress";
import { firstOf, nameOf } from "@/lib/peopleWords";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { PersonasField } from "./PersonasField";
import { lastText, personasText } from "./words";

const MOST = 200;

interface Draft {
  who: "one" | "several";
  email: string;
  first: string;
  last: string;
  list: string;
  personas: string[];
}
const EMPTY: Draft = { who: "one", email: "", first: "", last: "", list: "", personas: [] };

/** Reads "Dana Lund <dana@example.com>, ola@example.com". What is no address is kept as it was typed. */
export function readUsers(text: string): { users: NewUser[]; wrong: string[] } {
  const users = new Map<string, NewUser>();
  const wrong: string[] = [];
  for (const line of text.split(/[\n,;]+/).map((l) => l.trim()).filter(Boolean)) {
    const email = parseEmailAddress(line);
    if (!email) {
      wrong.push(line);
      continue;
    }
    const [first = "", ...last] = (/^(.*?)<[^<>]*>$/.exec(line)?.[1] ?? "").trim().replace(/^"|"$/g, "").split(/\s+/);
    if (!users.has(email)) users.set(email, { email, first_name: first, last_name: last.join(" ") });
  }
  return { users: [...users.values()], wrong };
}

function wrongList(text: string): string {
  const { users, wrong } = readUsers(text);
  if (wrong.length > 0) return `Not a whole email address: ${firstOf(wrong.map((w) => w.slice(0, 60)))}.`;
  return users.length > MOST ? `These are ${users.length}. Add up to ${MOST} at once.` : "";
}
const wrongOne = (text: string) => (text === "" || parseEmailAddress(text) ? "" : "This is not a whole email address.");

const wishOf = (d: Draft): NewUser[] => {
  if (d.who === "several") return readUsers(d.list).users;
  const email = parseEmailAddress(d.email);
  return email ? [{ email, first_name: d.first.trim(), last_name: d.last.trim() }] : [];
};

const sayAdded = (added: AccessUser[]) => `${added.length === 1 ? `${nameOf(added[0]!)} is` : `${plural(added.length, "user")} are`} added. The list now shows everyone who has never signed in.`;

/** Who of them is a user already. The answer follows the typing a little later. */
function useKnown(users: NewUser[]) {
  const { data: known } = useKnownAddresses(useDebounced(users, 300).slice(0, MOST).map((u) => u.email));
  const here = (known?.already ?? []).filter((k) => users.some((u) => u.email === k.asked));
  return { users, here, fresh: users.filter((u) => !here.some((k) => k.asked === u.email)) };
}

/** Adds people before their first sign-in, one or up to 200 (#3484). */
export function AddUsers({ onClose, onAdded, onOpen }: { onClose: () => void; onAdded: () => void; onOpen: (email: string) => void }) {
  const [d, setD] = React.useState(EMPTY);
  const add = useAddUsers(sayAdded);
  const set = (part: Partial<Draft>) => setD({ ...d, ...part });
  const { here, fresh } = useKnown(wishOf(d));
  const one = d.who === "one";
  return (
    <Sheet
      open
      title="Add users"
      onClose={onClose}
      dirty={JSON.stringify(d) !== JSON.stringify(EMPTY)}
      busy={add.isPending}
      onSubmit={() => add.mutate({ users: fresh, personas: d.personas }, { onSuccess: onAdded })}
      failure={add.error && `Nobody was added: ${add.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={add.isPending && "Adding…"}>{one || fresh.length === 0 ? "Add" : `Add ${plural(fresh.length, "user")}`}</Button></>}
    >
      <SegmentField label="Who" value={d.who} onChange={(who) => set({ who })} options={[{ value: "one", label: "One person" }, { value: "several", label: "Several people" }]} />
      {one ? <OnePerson d={d} set={set} here={here[0]?.user} onOpen={onOpen} /> : (
        <SeveralPeople d={d} set={set} fresh={fresh.length} here={here} />
      )}
      <PersonasField value={d.personas} onChange={(personas) => set({ personas })} help="They get them at their first sign-in, if the sign-in system confirms the address. A role from there can give more. Without a persona they cannot open the portal, but people can already share things with them.">
        {d.personas.includes("admin") && <Note tone="warn" title="Administrators can change everything here,">also who can do what.</Note>}
      </PersonasField>
      <p className="text-muted-foreground">The portal sends them no message. Send them the address of the portal yourself.</p>
    </Sheet>
  );
}

function OnePerson({ d, set, here, onOpen }: { d: Draft; set: (part: Partial<Draft>) => void; here?: AccessUser; onOpen: (email: string) => void }) {
  return (
    <>
      <TextField key="one" label="Email address" required max={254} example="dana@example.com" missing="Type an email address." help="The one that they will sign in with." value={d.email} onChange={(email) => set({ email })} check={wrongOne} error={here && `${nameOf(here)} has this address already.`} />
      {here && <Here user={here} onOpen={onOpen} />}
      <TextField label="First name" max={100} value={d.first} onChange={(first) => set({ first })} />
      <TextField label="Last name" max={100} value={d.last} onChange={(last) => set({ last })} />
    </>
  );
}

function SeveralPeople({ d, set, fresh, here }: { d: Draft; set: (part: Partial<Draft>) => void; fresh: number; here: KnownAddresses["already"] }) {
  const help = `One in each line, or with commas between them. Up to ${MOST}. A name can stand before the address: Dana Lund <dana@example.com>`;
  return (
    <>
      <TextAreaField key="several" label="Email addresses" required missing="Type the email addresses." help={help} value={d.list} onChange={(list) => set({ list })} check={wrongList} error={fresh === 0 && here.length > 0 ? "All of them are users already." : ""} />
      {fresh + here.length > 0 && <Found fresh={fresh} here={here} />}
    </>
  );
}

function Here({ user, onOpen }: { user: AccessUser; onOpen: (email: string) => void }) {
  return <p className="text-muted-foreground">{personasText(user) || (user.no_access ? "No access" : "No persona")}. {lastText(user)}. <Button type="button" variant="link" size="text" onClick={() => onOpen(user.email)}>Open this user</Button></p>;
}

function Found({ fresh, here }: { fresh: number; here: KnownAddresses["already"] }) {
  const one = here.length === 1;
  return (
    <Note title={<span role="status">{fresh ? plural(fresh, "new user") : "No new user"}.</span>}>
      {here.length > 0 && `${one ? "One is" : `${here.length} are`} already here and ${one ? "stays as it is" : "stay as they are"}: ${firstOf(here.map((k) => nameOf(k.user)))}.`}
    </Note>
  );
}
