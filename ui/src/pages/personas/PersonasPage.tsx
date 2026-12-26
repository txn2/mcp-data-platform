import * as React from "react";
import { Columns2, Copy, CopyPlus, IdCard, Plus, Trash2, Undo2, Users } from "lucide-react";

import { usePersonaList, type PersonaRow } from "@/api/admin/hooks/personaPages";
import { Button } from "@/components/ui/button";
import { soon } from "@/lib/soon";
import type { Action } from "@/components/ui/action-menu";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { Gap, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { firstOf, personaPage } from "@/lib/peopleWords";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { comparePage, PickToCompare } from "./ComparePersonas";
import { NewPersona } from "./NewPersona";
import { RemovePersona } from "./RemovePersona";
import { FOR, hasIt, OfN, ofN, SET_IN, SETTINGS } from "./words";

const FILTERS = [["role", "Role"], ["tool", "Tool"], ["connection", "Connection"], ["for", "Type"], ["people", "People"], ["set_in", "Source"]] as const;

type Doing = { what: "new"; like?: PersonaRow } | { what: "compare" | "remove"; p: PersonaRow };

const changedText = (p: PersonaRow) => (p.changed_at ? sayWhen(new Date(p.changed_at)) : "Unknown");

function PeopleCell({ p }: { p: PersonaRow }) {
  if (p.for === "program") return <span className="text-muted-foreground">{hasIt(p)}</span>;
  return p.people > 0 ? sayCount(p.people) : <span className="text-muted-foreground">None</span>;
}

const COLUMNS: ListColumn<PersonaRow>[] = [
  { id: "people", label: "People", text: hasIt, cell: (p) => <PeopleCell p={p} />, width: 110, order: "amount" },
  { id: "roles", label: "Roles", text: (p) => p.roles.join(", "), cell: (p) => (p.roles.length ? <span className="block truncate" title={firstOf(p.roles, 12)}>{firstOf(p.roles, 2)}</span> : <Gap kind="none" />), width: 210 },
  { id: "tools", label: "Tools", text: (p) => ofN(p.use.tools, p.use.tools_total), cell: (p) => <OfN n={p.use.tools} all={p.use.tools_total} />, width: 100, order: "amount" },
  { id: "connections", label: "Connections", text: (p) => ofN(p.use.connections, p.use.connections_total), cell: (p) => <OfN n={p.use.connections} all={p.use.connections_total} />, width: 120, order: "amount" },
  { id: "for", label: "Type", text: (p) => FOR[p.for].label, width: 140, hidden: true },
  { id: "set_in", label: "Source", text: (p) => SET_IN[p.set_in], width: 190, hidden: true },
  { id: "changed", label: "Last changed", text: changedText, cell: (p) => (p.changed_at ? <When at={p.changed_at} /> : <Gap kind="unknown" />), width: 112, order: "time" },
];

/** What can be done with one persona, in the list and on its page. */
export function removeAction(p: PersonaRow, onRemove: () => void): Action {
  if (p.set_in === "both" && !p.administrator) return { id: "back", label: "Reset to the configuration file…", icon: Undo2, onSelect: onRemove };
  return { id: "delete", label: "Delete…", icon: Trash2, reason: p.not_deletable, onSelect: onRemove };
}

const rowOf = (editable: boolean, alone: boolean, go: (path: string) => void, on: (doing: Doing) => void) => (p: PersonaRow): ListRow => ({
  id: p.name,
  name: p.display_name,
  href: inBase(personaPage(p.name)),
  onOpen: () => go(personaPage(p.name)),
  under: p.description,
  line: [hasIt(p), p.for === "external" ? "External people" : `${plural(p.use.tools, "tool")}, ${plural(p.use.connections, "connection")}`],
  actions: [
    [
      { id: "copy", label: "Copy ID", icon: Copy, onSelect: () => copyText(p.name, "The ID") },
      { id: "people", label: "View people", icon: Users, reason: p.for === "program" ? "This persona is for a program" : undefined, onSelect: () => go(personaPage(p.name, "people")) },
    ],
    [
      ...(editable ? [{ id: "like", label: "Duplicate…", icon: CopyPlus, onSelect: () => on({ what: "new", like: p }) }] : []),
      { id: "compare", label: "Compare…", icon: Columns2, reason: alone ? "There is no other persona to compare" : undefined, onSelect: () => on({ what: "compare", p }) },
    ],
  ],
  destructive: editable ? [removeAction(p, () => on({ what: "remove", p }))] : undefined,
});

const NOT_READ = { editable: false, combined: undefined };

/** What groups of people and their assistants can use, and who has it (#3479). */
export function PersonasPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = usePersonaList(state);
  const chosen = useSelection(list.rows, (p) => p.name);
  const [doing, setDoing] = React.useState<Doing | null>(null);
  const { editable, combined } = list.query.data ?? NOT_READ;
  return (
    <>
      <ListPage
        {...list}
        title="Personas"
        nouns={["persona", "personas"]}
        icon={IdCard}
        intro={<Intro combined={combined} go={onNavigate} />}
        state={state}
        onState={onState}
        startSort={{ key: "people", dir: "desc" }}
        ranked={false}
        wraps
        columns={COLUMNS}
        rowOf={rowOf(editable, list.all === 1, onNavigate, setDoing)}
        filters={FILTERS.map(([id, label]) => ({ id, label, options: list.choices(id) }))}
        searchLabel="Search personas and roles"
        action={(editable || !list.query.data) && <Button type="button" className={soon(list.query.data)} onClick={() => setDoing({ what: "new" })}><Plus aria-hidden />New persona</Button>}
        selection={{ ...chosen, actions: [[compareAction(chosen.items, onNavigate)]] }}
        notes={list.query.data && !editable && <Note title="Personas are set in the configuration file of the server.">They are read-only here. Change them in the file.</Note>}
        empty="Personas define what people can use in the portal. Create one and choose which roles from your sign-in system assign it."
      />
      {doing && <Do doing={doing} go={onNavigate} onClose={() => setDoing(null)} onDeleted={(name) => chosen.drop([name])} />}
    </>
  );
}

function compareAction(chosen: PersonaRow[], go: (path: string) => void): Action {
  const [a, b, more] = chosen;
  if (a && b && !more) return { id: "compare", label: "Compare", icon: Columns2, onSelect: () => go(comparePage(a.name, b.name)) };
  return { id: "compare", label: "Compare", icon: Columns2, reason: more ? "Select only two personas to compare" : "Select one more persona to compare", onSelect: () => undefined };
}

function Do({ doing, go, onClose, onDeleted }: { doing: Doing; go: (path: string) => void; onClose: () => void; onDeleted: (name: string) => void }) {
  if (doing.what === "new") return <NewPersona like={doing.like} onClose={onClose} onMade={(name) => go(personaPage(name))} />;
  if (doing.what === "compare") return <PickToCompare first={doing.p.name} onClose={onClose} onCompare={go} />;
  const done = (deleted: boolean) => {
    if (deleted) onDeleted(doing.p.name);
    onClose();
  };
  return <RemovePersona p={doing.p} onClose={onClose} onDone={done} />;
}

/** Why the order matters, or does not, in the words of the setting that decides it. */
function Intro({ combined, go }: { combined?: boolean; go: (path: string) => void }) {
  return (
    <>
      A persona defines what a group of people and their assistants can use. <span className={soon(combined)}>{combined ? "A person with several personas gets the permissions of all of them." : "If a person’s roles match several personas, the first one applies."}</span> <InnerLink inText to={SETTINGS} go={go}>Change this in Settings</InnerLink>
    </>
  );
}
