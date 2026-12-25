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
      {k.reserved_name && <Note tone="warn" title="Replace this key by one with another name.">Names that begin with user: are only for keys that people make themselves now. This one was made earlier and still works. Make a new key, give it to the program, and then delete this one.</Note>}
      {!wrong && k.access.administrator && <Note tone="warn" title="It can do everything here,">also make other keys and change who can do what.</Note>}
    </>
  );
}

function Ways({ k, onDo }: { k: ApiKey; onDo: (doing: KeyDoing) => void }) {
  if (k.set_in === "file") return <p className="text-muted-foreground">It is set in the configuration file of the server. Change it or remove it there.</p>;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" variant="outline" onClick={() => onDo({ what: "change", k })}><Pencil aria-hidden />Change…</Button>
      <Button type="button" variant="outline" reason={whyNotReplace(k)} onClick={() => onDo({ what: "replace", k })}><RefreshCw aria-hidden />Replace…</Button>
      <ActionMenu label="More for this key" variant="outline" destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDo({ what: "delete", keys: [k] }) }]} />
    </div>
  );
}

function About({ k, onNavigate }: { k: OneKey; onNavigate: (path: string) => void }) {
  const link = (path: string, name: string) => <ItemLink name={name} href={inBase(path)} onOpen={() => onNavigate(path)} />;
  return (
    <Facts>
      <Fact label="What it is for">{k.description ? <Long text={k.description} /> : <Gap kind="none">Nobody wrote it down</Gap>}</Fact>
      <Fact label="Belongs to">
        {k.owner ? <>{link(userPage(k.owner.email), nameOf(k.owner))}<Under>{sayAddress(k.owner.email)}</Under><Under>What it does counts as done by them.</Under></> : "A program"}
      </Fact>
      {!k.owner && <Program k={k} />}
      <Fact label="Persona">{k.access.personas.length ? <>{k.access.personas.map((p, i) => <React.Fragment key={p.name}>{i > 0 && ", "}{link(personaPage(p.name), p.display_name)}</React.Fragment>)}{!cannot(k) && <Under>{sayUse(k.access)}</Under>}</> : <Gap kind="none" />}</Fact>
      <Fact label="Roles"><Roles k={k} /></Fact>
      {Object.keys(k.attributes ?? {}).length > 0 && <Fact label="Fixed values"><Values of={k.attributes!} /></Fact>}
      <Fact label="Ends"><Ends k={k} /></Fact>
      <Fact label="Last used"><LastUsed k={k} />{k.calls > 0 && <span className="mt-1.5 block">{link(callsOf("key", k.name), `${plural(k.calls, "call")} in 7 days`)}</span>}</Fact>
      <Fact label="Made"><MadeBy k={k} /></Fact>
    </Facts>
  );
}

/** Of a program's key: whom to ask, and the address it acts under. */
function Program({ k }: { k: ApiKey }) {
  return (
    <>
      <Fact label="Who to ask">{k.contact ? <Person email={k.contact} /> : <Gap kind="none">Not set</Gap>}</Fact>
      {k.address && <Fact label="Acts as"><span className="wrap-anywhere">{k.address}</span><Under>Share something with this address to give it to the program.</Under></Fact>}
    </>
  );
}

const Under = ({ children }: { children: React.ReactNode }) => <span className="block text-xs text-muted-foreground wrap-anywhere">{children}</span>;

function MadeBy({ k }: { k: ApiKey }) {
  const name = useName(k.created_by);
  if (k.set_in === "file") return <>In the configuration file</>;
  if (!k.created_at) return <Gap kind="unknown" />;
  return <><When at={k.created_at} /> {k.made_by_owner ? "by its owner" : k.created_by && <>by <bdi>{name ?? k.created_by}</bdi></>}</>;
}

/** A list or a text whose rest waits for a press. */
function Rest({ all, onAll, more, less }: { all: boolean; onAll: (all: boolean) => void; more: string; less: string }) {
  return <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => onAll(!all)}>{all ? less : more}</Button>;
}

const LONG_TEXT = 160;

function Long({ text }: { text: string }) {
  const [all, setAll] = React.useState(false);
  if (text.length <= LONG_TEXT) return <>{text}</>;
  return <><span className="block">{all ? text : `${text.slice(0, LONG_TEXT - 10).trimEnd()}…`}</span><Rest all={all} onAll={setAll} more="Show all of it" less="Show less" /></>;
}

const FIRST = 5;

function Roles({ k }: { k: ApiKey }) {
  const [all, setAll] = React.useState(false);
  if (k.roles.length === 0) return <>The same as its owner has, also after a change</>;
  return (
    <>
      <span className="block">{(all ? k.roles : k.roles.slice(0, FIRST)).join(", ")}</span>
      {k.roles.length > FIRST && <Rest all={all} onAll={setAll} more={`Show all ${k.roles.length}`} less="Show fewer" />}
      {k.owner && <Under>Only for this key, in place of the roles of {ownerName(k)}.</Under>}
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
      <Under>Automations can read them, for example to know which company calls. {IN_FILE}</Under>
    </>
  );
}
