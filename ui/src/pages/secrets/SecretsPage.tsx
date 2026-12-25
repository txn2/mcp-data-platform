import * as React from "react";
import { Copy, ExternalLink, KeyRound, Lock, Plug, Plus, Trash2, Users } from "lucide-react";

import { useSecretList, type SecretRow } from "@/api/admin/hooks/secrets";
import { useListViews } from "@/api/portal/hooks/listViews";
import { useNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { ListPage, type ListRow } from "@/components/ui/list";
import type { FilterChoice } from "@/components/ui/list-filters";
import type { ListView } from "@/components/ui/list-views";
import type { Action } from "@/components/ui/action-menu";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, isNarrowed, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { NewSecret } from "./NewSecret";
import { NO_KEY, NoKey } from "./NoKey";
import { ChangeSecret, DeleteFromList, type Change } from "./SecretDoing";
import { columnsOf, lineOf, personasText } from "./columns";
import { doNot, LIST, noRequests, pageOf, pathOf, sayNamed, under, valueAct } from "./words";

const VIEWS: ListView[] = [
  { id: "needed", name: "Need a value", look: { ...EMPTY_LIST, filters: { state: ["waiting", "not_stored"] } } },
  { id: "ends", name: "Run out", look: { ...EMPTY_LIST, filters: { state: ["ran_out", "runs_out_soon"] } } },
  { id: "old", name: "Not used for 30 days", look: { ...EMPTY_LIST, filters: { last_used: ["90d", "older", "never"] } } },
];

type Doing = { what: "new"; name?: string; kind?: SecretRow["kind"] } | { what: "change"; name: string; change: Change } | { what: "delete"; rows: SecretRow[] };

/** What can be done with one from its row. */
function actionsOf(s: SecretRow, { store, go, on }: { store: boolean; go: (path: string) => void; on: (doing: Doing) => void }): Pick<ListRow, "actions" | "destructive"> {
  const reason = store ? undefined : NO_KEY;
  if (s.state === "not_stored") return { actions: [[{ id: "save", label: "Save it…", icon: Plus, reason, onSelect: () => on({ what: "new", name: s.name, kind: s.kind }) }]] };
  if (s.application) return { actions: [[{ id: "app", label: "Open the application", icon: ExternalLink, onSelect: () => go(pathOf(s.href ?? LIST)) }]] };
  const change = (what: Change) => () => on({ what: "change", name: s.name, change: what });
  const copy: Action[] = noRequests(s) ? [] : [{ id: "copy", label: "Copy the text for requests", icon: Copy, onSelect: () => copyText(s.placeholder, "The text for requests") }];
  return {
    actions: [copy, [
      { id: "value", label: `${valueAct(s)}…`, icon: KeyRound, reason, onSelect: change("value") },
      { id: "destinations", label: "Change where it may be sent…", icon: Plug, onSelect: change("destinations") },
      { id: "who", label: "Change who can use it…", icon: Users, onSelect: change("who") },
    ]],
    destructive: [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => on({ what: "delete", rows: [s] }) }],
  };
}

/** Where a row's name leads: to its page, to its application, or, where nothing is saved, to the form. */
function hrefOf(s: SecretRow) {
  if (s.state === "not_stored") return `${LIST}/new?${new URLSearchParams({ name: s.name, ...(s.kind === "totp" ? { kind: "totp" } : {}) })}`;
  return s.application && s.href ? pathOf(s.href) : pageOf(s.name);
}

interface PageProps {
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
  /** Its address was "New secret". */
  adding?: { name: string; kind: SecretRow["kind"] };
}

/** The passwords and keys that connections and automations use (#3488). */
export function SecretsPage({ currentPath, onNavigate, adding }: PageProps) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useSecretList(state);
  const views = useListViews("secrets", VIEWS);
  const [doing, setDoing] = React.useState<Doing | null>(adding ? { what: "new", ...adding } : null);
  const chosen = useSelection(list.rows, (s) => s.name);
  const store = list.query.data?.can_store ?? true;
  const project = projectOf(state);
  const names = useNames(list.rows.map((s) => s.updated_by));
  const personas = useSaid(list.choices("persona"));

  const columns = columnsOf({ project, personas, nameOf: (email) => names[email.toLowerCase()] ?? email });
  const rowOf = (s: SecretRow): ListRow => ({
    id: s.name,
    name: s.name,
    href: inBase(hrefOf(s)),
    onOpen: () => (s.state === "not_stored" ? store && setDoing({ what: "new", name: s.name, kind: s.kind }) : onNavigate(hrefOf(s))),
    under: under(s),
    line: lineOf(s, personasText(s, personas)),
    ...actionsOf(s, { store, go: onNavigate, on: setDoing }),
  });
  const close = () => {
    setDoing(null);
    if (adding) onNavigate(LIST, { replace: true });
  };

  return (
    <>
      <ListPage
        {...list}
        title="Secrets"
        nouns={["secret", "secrets"]}
        icon={Lock}
        intro={!list.load && <Intro facts={isNarrowed(state) ? undefined : list.query.data} onShow={(filters) => onState({ ...state, page: 1, filters })} />}
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        wraps
        columns={columns}
        rowOf={rowOf}
        filters={FILTERS.map(([id, label]) => ({ id, label, options: list.choices(id) }))}
        searchLabel="Search by name, connection or persona"
        views={views}
        action={store && list.query.data && <Button type="button" onClick={() => setDoing({ what: "new" })}><Plus aria-hidden />New secret</Button>}
        selection={{ ...chosen, actions: [], max: 500, destructive: [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setDoing({ what: "delete", rows: chosen.items }) }] }}
        notes={!store && <NoKey />}
        empty="Save a password or a key here once. Connections and automations then use its name, and nobody has to see the value."
      />
      <Open doing={doing} onClose={close} onSaved={(name) => { setDoing(null); onNavigate(pageOf(name)); }} onDeleted={(names) => { close(); chosen.drop(names); }} />
    </>
  );
}

/** The project that the list is narrowed to, when it is one. */
function projectOf({ filters: { project = [] } }: ListState) {
  return project.length === 1 && project[0] !== "none" ? project[0] : undefined;
}

function Open({ doing, onClose, onSaved, onDeleted }: { doing: Doing | null; onClose: () => void; onSaved: (name: string) => void; onDeleted: (names: string[]) => void }) {
  if (doing?.what === "new") return <NewSecret name={doing.name} kind={doing.kind} onClose={onClose} onSaved={onSaved} />;
  if (doing?.what === "change") return <ChangeSecret name={doing.name} change={doing.change} onClose={onClose} />;
  return doing && <DeleteFromList rows={doing.rows} onClose={onClose} onDone={onDeleted} />;
}

const FILTERS = [["state", "State"], ["sent_to", "May be sent to"], ["persona", "Persona"], ["project", "Project"], ["last_used", "Last used"]] as const;

/** The names of personas as the filter gives them. */
const useSaid = (choices: FilterChoice[]) => React.useMemo(() => {
  const names = new Map(choices.map((c) => [c.value, c.label ?? c.value]));
  return (persona: string) => names.get(persona) ?? persona;
}, [choices]);

type Facts = NonNullable<ReturnType<typeof useSecretList>["query"]["data"]>;

const INTRO = "Passwords and keys that connections and automations use. Nobody can read a value after it is saved.";

function Intro({ facts, onShow }: { facts?: Facts; onShow: (filters: ListState["filters"]) => void }) {
  if (!facts || facts.waiting + facts.not_stored === 0) return INTRO;
  const { waiting, not_stored: missing } = facts;
  const state = [waiting && "waiting", missing && "not_stored"].filter(Boolean) as string[];
  return (
    <>
      {INTRO}
      <span className="block">{sayNeeded(facts)} <Button type="button" variant="link" size="text" onClick={() => onShow({ state })}>Show {waiting + missing === 1 ? "it" : "them"}</Button></span>
    </>
  );
}

function sayNeeded({ waiting, not_stored: missing, stopped }: Facts) {
  return [
    missing === 1 && "One name is used, but no secret is saved under it.",
    missing > 1 && `${missing} names are used, but no secret is saved under them.`,
    waiting === 1 && "One secret waits for a value.",
    waiting > 1 && `${waiting} secrets wait for a value.`,
    stopped.total > 0 && `Until then, ${sayNamed(stopped)} ${doNot(stopped.total)} not work.`,
  ].filter(Boolean).join(" ");
}
