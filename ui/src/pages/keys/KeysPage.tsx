import * as React from "react";
import { CheckCheck, Copy, History, KeyRound, Pencil, Plus, RefreshCw, Trash2 } from "lucide-react";

import { useKey, useKeys, type ApiKey } from "@/api/admin/hooks/apiKeys";
import { useListViews } from "@/api/portal/hooks/listViews";
import { OnceSheet } from "@/components/patterns/OnceSheet";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { EMPTY_LIST, isNarrowed } from "@/lib/list";
import { copyText } from "@/lib/copyLink";
import { callsOf } from "@/lib/peopleWords";
import { useListAddress, type OpenRow } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { plural } from "@/lib/values";
import { ConfirmKey } from "./Attention";
import { whyNotChange, whyNotDelete, whyNotReplace, type KeyDoing } from "./doing";
import { ChangeKey, NewKey } from "./KeyForm";
import { DeleteKeys, ReplaceKey } from "./KeyQuestions";
import { KeySheet } from "./KeySheet";
import { ActsAsItself, BelongsTo, BROKEN, CanActAs, canActAsText, Ends, endsText, isBroken, LastUsed, lastUsedText, Made, madeByText, neverUsed, ownerName, rolesText, Soon, under, Wrong } from "./words";

const TO_DECIDE = ["unconfirmed", "was_contact"];

const VIEWS: ListView[] = [
  { id: "broken", name: "Do not work", look: { ...EMPTY_LIST, filters: { state: BROKEN } } },
  { id: "old", name: "Not used for 30 days", look: { ...EMPTY_LIST, filters: { last_used: ["90d", "older", "never"] } } },
];

const FILTERS = [["state", "State"], ["belongs_to", "Belongs to"], ["persona", "Persona"], ["last_used", "Last used"], ["made_by", "Made by"], ["set_in", "Set in"], ["attention", "To decide"]] as const;
/** The values of "Made by" that are not a person. */
const NOT_A_PERSON: Record<string, string> = { owner: "Its owner", file: "The configuration file", unknown: "Not known" };

const NOT_READ = { broken: 0, attention: 0, can_make: false };

const setIn = (k: ApiKey) => (k.set_in === "file" ? "The configuration file" : "The portal");

const keyRow = (k: ApiKey, open: OpenRow, onDo: (doing: KeyDoing) => void, onNavigate: (path: string) => void): ListRow => ({
  id: k.name,
  name: k.label,
  href: open.href(k.name),
  onOpen: () => open.onOpen(k.name),
  under: under(k) || undefined,
  line: [under(k), ownerName(k), k.attention === "was_contact" && <ActsAsItself key="itself" />, isBroken(k) ? <Wrong key="as" k={k} /> : canActAsText(k), k.state === "ends_soon" && <Soon key="ends" k={k} />, lastUsedText(k)].filter(Boolean),
  actions: [
    [{ id: "copy", label: "Copy the name", icon: Copy, onSelect: () => copyText(k.name, "The name") }, { id: "calls", label: "See its calls", icon: History, reason: neverUsed(k) && !k.last_used_at ? "It was never used" : undefined, onSelect: () => onNavigate(callsOf("key", k.name)) }],
    k.attention ? [{ id: "confirm", label: k.attention === "unconfirmed" ? "Confirm…" : "It is right as it is…", icon: CheckCheck, onSelect: () => onDo({ what: "confirm", k }) }] : [],
    [{ id: "change", label: "Change…", icon: Pencil, reason: whyNotChange(k), onSelect: () => onDo({ what: "change", k }) }, { id: "replace", label: "Replace the key…", icon: RefreshCw, reason: whyNotReplace(k), onSelect: () => onDo({ what: "replace", k }) }],
  ],
  destructive: [{ id: "delete", label: "Delete…", icon: Trash2, reason: whyNotDelete(k), onSelect: () => onDo({ what: "delete", keys: [k] }) }],
});

/** The keys that programs use the platform with (#3486). */
export function KeysPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const list = useKeys(state);
  const one = useKey(state, open, list);
  const views = useListViews("keys", VIEWS);
  const [doing, setDoing] = React.useState<KeyDoing | null>(null);
  const chosen = useSelection(list.rows, (k) => k.name);
  const { broken, attention, can_make: canMake } = list.query.data ?? NOT_READ;

  const columns: ListColumn<ApiKey>[] = [
    { id: "whose", label: "Belongs to", text: ownerName, cell: (k) => <BelongsTo k={k} />, width: 170 },
    { id: "as", label: "Can act as", text: canActAsText, cell: (k) => <CanActAs k={k} />, width: 170 },
    { id: "last", label: "Last used", text: lastUsedText, cell: (k) => <LastUsed k={k} />, width: 110, order: "time" },
    { id: "end", label: "Ends", text: endsText, cell: (k) => <Ends k={k} />, width: 125, order: "time" },
    { id: "made", label: "Made", text: (k) => madeByText(k, list.nameOf), cell: (k) => <Made k={k} by={madeByText(k, list.nameOf)} />, width: 125, order: "time" },
    { id: "roles", label: "Roles", text: rolesText, width: 170, hidden: true },
    { id: "set_in", label: "Set in", text: setIn, width: 150, hidden: true },
  ];
  const show = (filters: Record<string, string[]>) => onState({ ...state, page: 1, filters });
  const rowOf = (k: ApiKey) => keyRow(k, open, setDoing, onNavigate);
  return (
    <>
      <ListPage
        {...list}
        title="Keys"
        nouns={["key", "keys"]}
        icon={KeyRound}
        intro={!list.load && <Intro plain={isNarrowed(state)} broken={broken} attention={attention} onShow={show} />}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        wraps
        columns={columns}
        rowOf={rowOf}
        open={open.id}
        filters={FILTERS.map(([id, label]) => ({ id, label, options: list.choices(id, (v) => NOT_A_PERSON[v]) }))}
        searchLabel="Search by name, person or role"
        views={views}
        action={canMake && <Button type="button" onClick={() => setDoing({ what: "make" })}><Plus aria-hidden />New key</Button>}
        selection={canMake ? { ...chosen, actions: [], max: 500, destructive: [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setDoing({ what: "delete", keys: chosen.items }) }] } : undefined}
        notes={list.query.data && !canMake && ONLY_FILE}
        empty="Make one when a program has to use the platform and nobody can sign in for it."
      />
      {open.id && <KeySheet {...one} id={open.id} onDo={setDoing} onNavigate={onNavigate} />}
      {doing && <Doing doing={doing} onDo={setDoing} onDeleted={(names) => { chosen.drop(names); if (names.includes(open.id ?? "")) open.onClose(); }} />}
    </>
  );
}

const ONLY_FILE = <p className="text-muted-foreground">Keys are set in the configuration file of the server. Here you can read them. This portal has no database to keep others.</p>;

/** A number of keys that somebody should look at, with the way to them. */
/** The label begins with the words that are seen, for who presses it by saying them. */
function These({ n, one, many, onShow }: { n: number; one: string; many: string; onShow: () => void }) {
  if (n === 0) return null;
  return <span className="block"><b>{plural(n, one, many)}.</b> <Button type="button" variant="link" size="text" aria-label={`Show ${n === 1 ? "it" : "them"}: ${plural(n, one, many)}`} onClick={onShow}>Show {n === 1 ? "it" : "them"}</Button></span>;
}

function Intro({ plain, broken, attention, onShow }: { /** The list is searched or filtered, so its numbers would be about other keys. */ plain: boolean; broken: number; attention: number; onShow: (filters: Record<string, string[]>) => void }) {
  return (
    <>
      With a key, a program can use the platform without signing in. People make their own keys in Settings; they are listed here too.
      {!plain && <These n={broken} one="key does not work" many="keys do not work" onShow={() => onShow({ state: BROKEN })} />}
      {!plain && <These n={attention} one="key needs a decision from you" many="keys need a decision from you" onShow={() => onShow({ attention: TO_DECIDE })} />}
    </>
  );
}

/** The window over the list for what is being done. */
function Doing({ doing, onDo, onDeleted }: { doing: KeyDoing; onDo: (doing: KeyDoing | null) => void; onDeleted: (names: string[]) => void }) {
  const close = () => onDo(null);
  const made = (again: boolean) => ({ key: k, value }: { key: ApiKey; value: string }) => onDo({ what: "made", k, value, again });
  switch (doing.what) {
    case "make": return <NewKey owner={doing.owner} onClose={close} onMade={made(false)} />;
    case "change": return <ChangeKey k={doing.k} onClose={close} />;
    case "replace": return <ReplaceKey k={doing.k} onClose={close} onMade={made(true)} />;
    case "confirm": return <ConfirmKey k={doing.k} onClose={close} />;
    case "delete": return <DeleteKeys keys={doing.keys} onClose={close} onDone={() => { close(); onDeleted(doing.keys.map((k) => k.name)); }} />;
    case "made": return <NewValue {...doing} onClose={close} />;
  }
}

function NewValue({ k, value, again, onClose }: Extract<KeyDoing, { what: "made" }> & { onClose: () => void }) {
  return (
    <OnceSheet
      title={again ? "The key is replaced" : "Your new key"}
      about={k.label}
      what="the key"
      values={[{ label: "Key", value }]}
      warning={again ? "The old key does not work any more, and the new one cannot be shown again. You would have to replace it once more." : "The key cannot be shown again. You would have to replace it."}
      onClose={onClose}
    >
      <p className="text-muted-foreground">Paste it into the program that needs it. Whoever has the key can do everything that it can do.</p>
      <p className="text-muted-foreground">{k.expires_at ? `It works until ${endsText(k)}.` : "It works until someone deletes it."}</p>
    </OnceSheet>
  );
}
