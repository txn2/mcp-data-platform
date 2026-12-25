import * as React from "react";
import { Ban, History, IdCard, Mail, RotateCcw, UserPlus, Users } from "lucide-react";

import { useUserList, type AccessUser } from "@/api/admin/hooks/users";
import { useListViews } from "@/api/portal/hooks/listViews";
import { useNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Gap } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, isNarrowed } from "@/lib/list";
import { callsByPerson, nameOf, userPage } from "@/lib/peopleWords";
import { isUnconfirmed, sayAddress } from "@/lib/person";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { AddPersonas } from "./AccessSheets";
import { AddUsers } from "./AddUsers";
import { AskNoAccess } from "./UserQuestions";
import { givenBy, hasName, isExternal, Last, lastText, Personas, personasText } from "./words";

const VIEWS: ListView[] = [
  { id: "none", name: "Without a persona", look: { ...EMPTY_LIST, filters: { access: ["no_persona"] } } },
  { id: "never", name: "Never signed in", look: { ...EMPTY_LIST, filters: { last_sign_in: ["never"] } } },
  { id: "stopped", name: "No access", look: { ...EMPTY_LIST, filters: { access: ["no_access"] } } },
];
const FILTERS = [["access", "Access"], ["persona", "Persona"], ["given_by", "Given by"], ["last_sign_in", "Last sign-in"], ["role", "Role"]] as const;

type Doing = { what: "add" } | { what: "personas"; users: AccessUser[] } | { what: "access"; users: AccessUser[]; on: boolean };

const someOf = (all: string[], few = 2) => (all.length > few ? `${all.slice(0, few).join(", ")} and ${all.length - few} more` : all.join(", "));
const Few = ({ all, few }: { all: string[]; few?: number }) => (all.length ? <span className="block truncate" title={someOf(all, 12)}>{someOf(all, few)}</span> : <Gap kind="none" />);

function columnsOf(by: (email: string) => string): ListColumn<AccessUser>[] {
  return [
    { id: "personas", label: "Personas", text: (u) => (u.no_access ? "No access" : personasText(u) || "None"), cell: (u) => <Personas u={u} />, width: 190 },
    { id: "given_by", label: "Given by", text: (u) => givenBy(u, by), cell: (u) => <span className="line-clamp-2 whitespace-normal">{givenBy(u, by)}</span>, width: 230 },
    { id: "last_sign_in", label: "Last sign-in", text: lastText, cell: (u) => <Last u={u} />, width: 120, order: "time" },
    { id: "roles", label: "Roles", text: (u) => u.roles.join(", "), cell: (u) => <Few all={u.roles} />, width: 190, hidden: true },
    { id: "others", label: "Other addresses", text: (u) => u.aliases.join(", "), cell: (u) => <Few all={u.aliases} few={1} />, width: 200, hidden: true },
  ];
}

/** Another address that a search found somebody by. */
function also(u: AccessUser, q: string) {
  const text = q.trim().toLowerCase();
  if (!text || `${nameOf(u)} ${u.address}`.toLowerCase().includes(text)) return "";
  const found = u.aliases.find((a) => a.toLowerCase().includes(text));
  return found ? `Also ${found}` : "";
}

const copies = (u: AccessUser) => (isUnconfirmed(u.address) ? [] : [{ id: "copy", label: "Copy the email address", icon: Mail, onSelect: () => copyText(u.address, "The email address") }]);

const rowOf = (q: string, go: (path: string) => void, on: (doing: Doing) => void) => (u: AccessUser): ListRow => {
  const access = u.no_access
    ? { id: "clear", label: "Clear No access…", icon: RotateCcw, onSelect: () => on({ what: "access", users: [u], on: false }) }
    : { id: "stop", label: "Set to No access…", icon: Ban, onSelect: () => on({ what: "access", users: [u], on: true }) };
  return {
    id: u.email,
    name: nameOf(u),
    href: inBase(userPage(u.email)),
    onOpen: () => go(userPage(u.email)),
    under: also(u, q) || (hasName(u) ? sayAddress(u.address) : "No name"),
    line: [u.no_access ? "No access" : personasText(u) || "No persona", lastText(u)],
    actions: [
      [...copies(u), { id: "calls", label: "See what they did", icon: History, reason: u.last_sign_in ? undefined : "They have not signed in yet", onSelect: () => go(callsByPerson(u.email)) }],
      [{ id: "personas", label: "Add personas…", icon: IdCard, reason: isExternal(u) ? "External people have only their external one" : undefined, onSelect: () => on({ what: "personas", users: [u] }) }],
      ...(u.no_access ? [[access]] : []),
    ],
    destructive: u.no_access ? undefined : [access],
  };
};

/** Everyone who has signed in, and those whom an administrator has added (#3484). */
export function UsersPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useUserList(state);
  const views = useListViews("users", VIEWS);
  const [doing, setDoing] = React.useState<Doing | null>(null);
  const chosen = useSelection(list.rows, (u) => u.email);
  const names = useNames(list.rows.map((u) => u.no_access?.by));
  const without = isNarrowed(state) ? 0 : (list.query.data?.without_persona ?? 0);
  const show = (filters: typeof state.filters) => onState({ ...state, q: "", page: 1, filters });
  const some = (what: "personas" | "stop" | "clear") => () => setDoing(what === "personas" ? { what, users: chosen.items } : { what: "access", users: chosen.items, on: what === "stop" });

  return (
    <>
      <ListPage
        {...list}
        title="Users"
        nouns={["user", "users"]}
        icon={Users}
        intro={!list.load && <Intro without={without} onShow={() => show({ access: ["no_persona"] })} />}
        state={state}
        onState={onState}
        startSort={{ key: "last_sign_in", dir: "desc" }}
        ranked={false}
        wraps
        columns={columnsOf((email) => names[email.toLowerCase()] ?? email)}
        rowOf={rowOf(state.q, onNavigate, setDoing)}
        filters={FILTERS.map(([id, label]) => ({ id, label, options: list.choices(id) }))}
        searchLabel="Search by name, email address or role"
        views={views}
        action={<Button type="button" onClick={() => setDoing({ what: "add" })}><UserPlus aria-hidden />Add users</Button>}
        selection={{
          ...chosen,
          max: 200,
          ...forSeveral(chosen.items, some),
        }}
        empty="People are listed when they sign in for the first time. You can add them before that, with the personas that they will get."
      />
      <Doings doing={doing} onClose={() => setDoing(null)} onDone={chosen.clear} />
      {doing?.what === "add" && <AddUsers onClose={() => setDoing(null)} onAdded={() => { setDoing(null); show({ last_sign_in: ["never"] }); }} onOpen={(email) => onNavigate(userPage(email))} />}
    </>
  );
}

/** What can be done with the users that are selected. */
function forSeveral(users: AccessUser[], some: (what: "personas" | "stop" | "clear") => () => void) {
  const stopped = users.filter((u) => u.no_access).length;
  return {
    actions: [
      [{ id: "personas", label: "Add personas…", icon: IdCard, onSelect: some("personas") }],
      stopped > 0 ? [{ id: "clear", label: "Clear No access…", icon: RotateCcw, onSelect: some("clear") }] : [],
    ],
    destructive: stopped < users.length ? [{ id: "stop", label: "Set to No access…", icon: Ban, onSelect: some("stop") }] : [],
  };
}

/** One user is changed only as they were shown. Several are changed as they are. */
const versionOf = (users: AccessUser[]) => (users.length === 1 ? users[0]!.version : undefined);

function Doings({ doing, ...rest }: { doing: Doing | null; onClose: () => void; onDone: () => void }) {
  if (doing?.what === "personas") return <AddPersonas {...rest} users={doing.users} version={versionOf(doing.users)} />;
  if (doing?.what === "access") return <AskNoAccess {...rest} users={doing.users} on={doing.on} version={versionOf(doing.users)} />;
  return null;
}

function Intro({ without, onShow }: { without: number; onShow: () => void }) {
  return (
    <>
      Everyone who has signed in, and those whom an administrator has added.
      {without > 0 && <span className="block">{without === 1 ? "One user has signed in without a persona, so they" : `${without} users have signed in without a persona, so they`} cannot open the portal. <Button type="button" variant="link" size="text" onClick={onShow}>Show {without === 1 ? "this user" : "them"}</Button></span>}
    </>
  );
}
