import * as React from "react";
import { KeyRound, Pencil, RefreshCw, Trash2 } from "lucide-react";

import type { ApiKey, OneKey, useKey } from "@/api/admin/hooks/apiKeys";
import { Person } from "@/components/patterns/Person";
import { useName } from "@/api/portal/hooks/names";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { ListSheet } from "@/components/ui/list-sheet";
import { Note } from "@/components/ui/say";
import { Fact, Facts, Gap, ItemLink, When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { callsOf, nameOf, personaPage, sayUse, userPage } from "@/lib/peopleWords";
import { sayAddress } from "@/lib/person";
import { plural } from "@/lib/values";
import { AttentionNote } from "./Attention";
import { IN_FILE, whyNotReplace, type KeyDoing } from "./doing";
import { cannot, Ends, LastUsed, ownerName, trouble } from "./words";

/** One key, whole, beside the list. */
export function KeySheet({ item, id, onDo, onNavigate, ...sheet }: ReturnType<typeof useKey> & {
  id: string;
  onDo: (doing: KeyDoing) => void;
  onNavigate: (path: string) => void;
}) {
  return (
    <ListSheet {...sheet} id={id} icon={KeyRound} title={item?.label ?? "Key"} what="This key">
      {item && (
        <>
          <Heed k={item} onDo={onDo} />
          <Ways k={item} onDo={onDo} />
          <About k={item} onNavigate={onNavigate} />
        </>
      )}
    </ListSheet>
  );
}

/** What is wrong with it, or what to be careful about. */
function Heed({ k, onDo }: { k: ApiKey; onDo: (doing: KeyDoing) => void }) {
  const wrong = trouble(k);
  return (
    <>
      <AttentionNote k={k} onDo={onDo} />
      {wrong && <Note tone="warn" title={wrong.title}>{wrong.text}</Note>}
      {k.reserved_name && <Note tone="warn" title="Replace this key with one that has a different name.">Names that start with “user:” are now reserved for keys that people create themselves. This key still works. Create a new key, update the program, then delete this one.</Note>}
      {!wrong && k.access.administrator && <Note tone="warn" title="This key can change everything in the portal,">including other keys and permissions.</Note>}
    </>
  );
}

function Ways({ k, onDo }: { k: ApiKey; onDo: (doing: KeyDoing) => void }) {
  if (k.set_in === "file") return <p className="text-muted-foreground">Set in the configuration file of the server. Change or remove it there.</p>;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" variant="outline" onClick={() => onDo({ what: "change", k })}><Pencil aria-hidden />Edit…</Button>
      <Button type="button" variant="outline" reason={whyNotReplace(k)} onClick={() => onDo({ what: "replace", k })}><RefreshCw aria-hidden />Replace…</Button>
      <ActionMenu label="More actions" variant="outline" destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDo({ what: "delete", keys: [k] }) }]} />
    </div>
  );
}

function About({ k, onNavigate }: { k: OneKey; onNavigate: (path: string) => void }) {
  const link = (path: string, name: string) => <ItemLink name={name} href={inBase(path)} onOpen={() => onNavigate(path)} />;
  return (
    <Facts>
      <Fact label="Description">{k.description ? <Long text={k.description} /> : <Gap kind="none">No description</Gap>}</Fact>
      <Fact label="Owner">
        {k.owner ? <>{link(userPage(k.owner.email), nameOf(k.owner))}<Under>{sayAddress(k.owner.email)}</Under><Under>Activity is recorded as this person’s activity.</Under></> : "A program"}
      </Fact>
      {!k.owner && <Program k={k} />}
      <Fact label="Persona">{k.access.personas.length ? <>{k.access.personas.map((p, i) => <React.Fragment key={p.name}>{i > 0 && ", "}{link(personaPage(p.name), p.display_name)}</React.Fragment>)}{!cannot(k) && <Under>{sayUse(k.access)}</Under>}</> : <Gap kind="none" />}</Fact>
      <Fact label="Roles"><Roles k={k} /></Fact>
      {Object.keys(k.attributes ?? {}).length > 0 && <Fact label="Fixed attributes"><Values of={k.attributes!} /></Fact>}
      <Fact label="Expires"><Ends k={k} /></Fact>
      <Fact label="Last used"><LastUsed k={k} />{k.calls > 0 && <span className="mt-1.5 block">{link(callsOf("key", k.name), `${plural(k.calls, "call")} in 7 days`)}</span>}</Fact>
      <Fact label="Created"><MadeBy k={k} /></Fact>
    </Facts>
  );
}

/** Of a program's key: whom to ask, and the address it acts under. */
function Program({ k }: { k: ApiKey }) {
  return (
    <>
      <Fact label="Contact">{k.contact ? <Person email={k.contact} /> : <Gap kind="none">Not set</Gap>}</Fact>
      {k.address && <Fact label="Acts as"><span className="wrap-anywhere">{k.address}</span><Under>To give the program access to an item, share the item with this address.</Under></Fact>}
    </>
  );
}

const Under = ({ children }: { children: React.ReactNode }) => <span className="block text-xs text-muted-foreground wrap-anywhere">{children}</span>;

function MadeBy({ k }: { k: ApiKey }) {
  const name = useName(k.created_by);
  if (k.set_in === "file") return <>Configuration file</>;
  if (!k.created_at) return <Gap kind="unknown" />;
  return <><When at={k.created_at} /> {k.made_by_owner ? "by the owner" : k.created_by && <>by <bdi>{name ?? k.created_by}</bdi></>}</>;
}

/** A list or a text whose rest waits for a press. */
function Rest({ all, onAll, more, less }: { all: boolean; onAll: (all: boolean) => void; more: string; less: string }) {
  return <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => onAll(!all)}>{all ? less : more}</Button>;
}

const LONG_TEXT = 160;

function Long({ text }: { text: string }) {
  const [all, setAll] = React.useState(false);
  if (text.length <= LONG_TEXT) return <>{text}</>;
  return <><span className="block">{all ? text : `${text.slice(0, LONG_TEXT - 10).trimEnd()}…`}</span><Rest all={all} onAll={setAll} more="Show more" less="Show less" /></>;
}

const FIRST = 5;

function Roles({ k }: { k: ApiKey }) {
  const [all, setAll] = React.useState(false);
  if (k.roles.length === 0) return <>Same as the owner’s roles, including later changes</>;
  return (
    <>
      <span className="block">{(all ? k.roles : k.roles.slice(0, FIRST)).join(", ")}</span>
      {k.roles.length > FIRST && <Rest all={all} onAll={setAll} more={`Show all ${k.roles.length}`} less="Show fewer" />}
      {k.owner && <Under>Set for this key. They replace the roles of {ownerName(k)}.</Under>}
    </>
  );
}

function Values({ of }: { of: Record<string, string> }) {
  const [all, setAll] = React.useState(false);
  const values = Object.entries(of);
  return (
    <>
      <ul>{(all ? values : values.slice(0, FIRST)).map(([name, value]) => <li key={name}><code className="font-mono text-code">{name}</code> {value}</li>)}</ul>
      {values.length > FIRST && <Rest all={all} onAll={setAll} more={`Show all ${values.length}`} less="Show fewer" />}
      <Under>Automations can read these values, for example to identify the calling company. {IN_FILE}</Under>
    </>
  );
}
