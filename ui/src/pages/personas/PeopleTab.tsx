import * as React from "react";
import { Mail, UserMinus, UserPlus, Users } from "lucide-react";

import { useKeys } from "@/api/admin/hooks/apiKeys";
import { useAddedByHand, useChangeMembers, useMembers, type PersonaMember, type PersonaPage } from "@/api/admin/hooks/personaPages";
import { useNames } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { firstOf, listed, nameOf, quoted, userPage } from "@/lib/peopleWords";
import { isUnconfirmed, sayAddress } from "@/lib/person";
import type { PickItem } from "@/lib/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { nameInTitle } from "@/lib/question";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, Loaded } from "@/pages/connections/parts";
import { LOSE } from "./words";

const PER_PAGE = 25;
const VIEWS = [["", "All"], ["by_role", "By role"], ["by_hand", "Added individually"], ["also", "With another persona"], ["not_counted", "Not in effect yet"]] as const;

type Go = (path: string, opts?: { replace?: boolean }) => void;

/** Who has a persona, and why each of them does. Programs have it through their API keys. */
export function PeopleTab({ p, currentPath, go }: { p: PersonaPage; currentPath: string; go: Go }) {
  if (p.for !== "program") return <People p={p} currentPath={currentPath} go={go} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <Keys p={p} go={go} />
      {p.people > 0 && <People p={p} currentPath={currentPath} go={go} />}
    </div>
  );
}

function Keys({ p, go }: { p: PersonaPage; go: Go }) {
  const keys = useKeys({ ...EMPTY_LIST, filters: { persona: [p.name] } });
  const all = `/admin/keys?${new URLSearchParams({ "f.persona": p.name })}`;
  return (
    <SectionCard title="API keys" action={<InnerLink to={all} go={go}>Open Keys</InnerLink>}>
      <Loaded from={{ data: keys.query.data && keys.rows, isError: keys.query.isError, refetch: keys.query.refetch }} what="The API keys">
        {(rows) => (rows.length === 0 ? <p>No API keys have this persona. Create a key under Keys and give it one of this persona’s roles.</p> : (
          <Few items={rows} few={10} label="API keys" idOf={(k) => k.name}>
            {(k) => <li className="border-b py-1.5 wrap-anywhere last:border-b-0"><span className="font-medium">{k.label}</span><span className="block text-muted-foreground">{k.last_used_at ? `Last used ${sayWhen(new Date(k.last_used_at))}` : "Last use unknown"}</span></li>}
          </Few>
        ))}
      </Loaded>
    </SectionCard>
  );
}

/* ---------- the people ---------- */

/** The views as buttons, with how many are in each. The last one is there only while somebody is in it. */
function Views({ state, onState, counts }: { state: ListState; onState: (state: ListState) => void; counts: { value: string; count?: number }[] }) {
  const on = state.filters.view?.[0] ?? "";
  const n = (view: string) => counts.find((c) => c.value === (view || "everyone"))?.count;
  const shown = VIEWS.filter(([view]) => view !== "not_counted" || on === view || (n(view) ?? 0) > 0);
  return (
    <div className="max-w-full min-w-0">
      <SegmentedControl
        label="Filter people"
        value={on}
        onChange={(view) => onState({ ...state, page: 1, filters: { ...state.filters, view: view ? [view] : [] } })}
        options={shown.map(([value, label]) => ({ value: value as string, label, text: n(value) === undefined ? label : `${label} ${sayCount(n(value)!)}` }))}
        className="max-w-full flex-wrap"
      />
    </div>
  );
}

type SaysBy = (m: PersonaMember) => string;

/** "By the role finance" and "Added by Lisa Chang, 12 days ago" */
const howOf = (m: PersonaMember, by: SaysBy) => [m.roles.length > 0 && `Assigned by the ${m.roles.length === 1 ? "role" : "roles"} ${listed(m.roles)}`, m.by_hand && `Added by ${by(m)}`].filter(Boolean) as string[];
const alsoOf = (m: PersonaMember) => m.also.map((a) => a.display_name).join(", ");

const columns = (by: SaysBy): ListColumn<PersonaMember>[] => [
  { id: "how", label: "Assigned by", text: (m) => howOf(m, by).join(". "), cell: (m) => <How m={m} by={by} />, width: 300 },
  { id: "also", label: "Other personas", text: alsoOf, width: 180 },
];

function How({ m, by }: { m: PersonaMember; by: SaysBy }) {
  return (
    <span className="grid whitespace-normal wrap-anywhere">
      {howOf(m, by).map((line) => <span key={line}>{line}</span>)}
      {!m.counted && <span className="text-warning">Not in effect yet, because the sign-in system has not confirmed the email address.</span>}
    </span>
  );
}

const rowOf = (p: PersonaPage, by: SaysBy, go: Go, onRemove: (m: PersonaMember) => void) => (m: PersonaMember): ListRow => ({
  id: m.email,
  name: nameOf(m),
  href: inBase(userPage(m.email)),
  onOpen: () => go(userPage(m.email)),
  under: nameOf(m) === m.email ? undefined : sayAddress(m.email),
  line: [howOf(m, by).join(". "), m.also.length > 0 && `Also has ${alsoOf(m)}`, !m.counted && "Not in effect yet, because the sign-in system has not confirmed the email address"].filter(Boolean) as string[],
  actions: isUnconfirmed(m.email) ? undefined : [[{ id: "mail", label: "Copy the email address", icon: Mail, onSelect: () => copyText(m.email, "The email address") }]],
  destructive: p.editable || m.by_hand ? [{ id: "remove", label: "Remove from this persona…", icon: UserMinus, reason: m.not_removable, onSelect: () => onRemove(m) }] : undefined,
});

type Doing = "add" | PersonaMember | null;

function useBy(rows: PersonaMember[]): SaysBy {
  const names = useNames(rows.map((m) => m.by_hand?.assigned_by));
  return ({ by_hand: hand }) => (hand ? `${names[hand.assigned_by.toLowerCase()] ?? hand.assigned_by}${hand.assigned_at ? `, ${sayWhen(new Date(hand.assigned_at))}` : ""}` : "");
}

function emptyText(p: PersonaPage): string {
  if (p.for === "external") return "External people get this persona when they sign in with one of its roles.";
  return p.roles.length > 0 ? "People get this persona when they sign in with one of its roles, or when you add them." : "Add roles that assign this persona, or add people.";
}

function People({ p, currentPath, go }: { p: PersonaPage; currentPath: string; go: Go }) {
  const [state, onState] = useListAddress(currentPath, go);
  const list = useMembers(p.name, state, PER_PAGE);
  const [doing, setDoing] = React.useState<Doing>(null);
  const by = useBy(list.rows);
  const close = () => setDoing(null);
  const external = p.for === "external";
  return (
    <>
      <ListPage
        {...list}
        title="People"
        within="bar"
        nouns={["person", "people"]}
        icon={Users}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        perPage={PER_PAGE}
        wraps
        columns={columns(by)}
        rowOf={rowOf(p, by, go, setDoing)}
        parts={!external && list.all !== 0 && <Views state={state} onState={onState} counts={list.query.data?.filters.view ?? []} />}
        partFilter="view"
        searchLabel="Search by name, email or role"
        action={!external && <Button type="button" onClick={() => setDoing("add")}><UserPlus aria-hidden />Add people</Button>}
        notes={external && <p className="text-muted-foreground">External people can get this persona only through a role.</p>}
        emptyTitle="No people"
        empty={emptyText(p)}
      />
      {doing === "add" && <AddPeople p={p} onClose={close} />}
      {doing && doing !== "add" && <RemoveMember p={p} m={doing} onClose={close} />}
    </>
  );
}

const sayAdded = (members: PersonaMember[]) => {
  const waiting = members.filter((m) => !m.counted).length;
  const who = members.length === 1 ? nameOf(members[0]!) : plural(members.length, "person", "people");
  if (waiting === members.length) return `${who} added. Takes effect when the sign-in system confirms the email address.`;
  return `${who} added. Takes effect with the next request${waiting ? `, and for ${sayCount(waiting)} of them when the sign-in system confirms the email address` : ""}.`;
};

function AddPeople({ p, onClose }: { p: PersonaPage; onClose: () => void }) {
  const [people, setPeople] = React.useState<string[]>([]);
  const add = useChangeMembers(p.name, sayAdded);
  const base = usePeopleSource();
  const { data: added = [] } = useAddedByHand(p.name, base.items?.map((i) => i.id) ?? []);
  const names = useNames(people);
  const reasonOf = (i: PickItem) => {
    if (added.includes(i.id)) return "Already added";
    // An external person has only the persona that their role gives.
    return i.mark?.includes("External") ? "External people can get a persona only through a role" : undefined;
  };
  const source = { ...base, items: base.items?.map((i) => ({ ...i, reason: reasonOf(i) })) };
  return (
    <Sheet
      open
      kind="small"
      title={`Add people to ${nameInTitle(p.display_name, "persona")}`}
      onClose={onClose}
      dirty={people.length > 0}
      busy={add.isPending}
      onSubmit={() => add.mutate({ add: people }, { onSuccess: onClose })}
      failure={add.error && `No people were added: ${add.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={add.isPending && "Adding…"}>{add.isError ? "Try again" : "Add"}</Button></>}
    >
      <PickManyField label="People" required missing="Choose at least one person." source={source} max={200} help="Their existing personas are kept." value={people} onChange={(next) => setPeople(next)} />
      {people.length > 0 && <p role="status">{firstOf(people.map((e) => names[e] ?? e))} can then use {plural(p.use.tools, "tool")} and {plural(p.use.connections, "connection")} through this persona.</p>}
      {p.administrator && <Note tone="warn" title="Administrators can change everything here,">including permissions.</Note>}
    </Sheet>
  );
}

/** What somebody has when the persona is taken away. */
function afterwards(p: PersonaPage, m: PersonaMember): string {
  if (!m.counted && m.roles.length === 0) return "The persona is not in effect for them yet, so nothing changes.";
  if (m.roles.length > 0) return `They keep this persona, because the role ${m.roles[0]} also assigns it.`;
  if (m.instead.length === 0) return `They have no other persona, so they ${LOSE}.`;
  const names = listed(m.instead.map((i) => quoted(i.display_name)));
  if (m.also.length > 0) return `They still have ${names}. They lose permissions that only “${p.display_name}” allows.`;
  return `They get ${names} instead.`;
}

function RemoveMember({ p, m, onClose }: { p: PersonaPage; m: PersonaMember; onClose: () => void }) {
  const remove = useChangeMembers(p.name, () => `${nameOf(m)} was removed`);
  if (p.administrator && p.people === 1 && m.counted && m.roles.length === 0) return <ConfirmDialog open onOpenChange={onClose} blocked title="At least one administrator is required" description="Add another person to this persona first." />;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Remove ${nameInTitle(nameOf(m), "person")}?`}
      name={nameOf(m)}
      description={<p>{afterwards(p, m)} Their items are kept.</p>}
      confirmLabel="Remove"
      cancelLabel="Cancel"
      destructive
      onConfirm={() => remove.mutateAsync({ remove: m.email }).then(onClose, (e: Error) => { throw new Error(`The person could not be removed: ${e.message}`); })}
    />
  );
}
