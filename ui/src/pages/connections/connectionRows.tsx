import { BookOpen, Copy, KeyRound, LogIn, Pencil, Plug, Trash2 } from "lucide-react";

import type { ConnectionState, ListedConnection, useConnections } from "@/api/admin/hooks/connectionList";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { markdownToPlainText } from "@/lib/markdownText";
import { plural, sayWhen } from "@/lib/values";
import { StateCell } from "./ConnectionState";
import { kindLabel, KINDS, pageOf, SET_IN, STATES, stateWord, whyOf, wordOf } from "./words";

// The columns, rows and filters of the list of connections (#3461).

const bare = (address = "") => address.replace(/^https?:\/\//, "");
const addedBy = (c: ListedConnection, nameOf: (email: string) => string) => {
  if (c.set_in === "system") return "Portal";
  return c.set_in === "file" ? "Configuration file" : nameOf(c.added_by ?? "");
};
const sayProjects = ({ projects = [] }: ListedConnection) => (projects.length > 1 ? plural(projects.length, "project") : (projects[0]?.name ?? "None"));

/** What is wrong with it can be put right from its row. */
function mending(c: ListedConnection, go: (path: string) => void): Action[] {
  const has = (state: ConnectionState) => c.problems.some((p) => p.state === state);
  const never = c.sign_in?.state === "never";
  return [
    ...(has("waiting") ? (c.waiting_for ?? []).map((secret) => ({ id: `value-${secret}`, label: "Enter value…", hint: secret, icon: KeyRound, onSelect: () => go(`/admin/secrets/${encodeURIComponent(secret)}`) })) : []),
    ...(has("sign_in") || has("not_renewed") ? [{ id: "sign-in", label: never ? "Sign in…" : "Sign in again…", icon: LogIn, onSelect: () => go(pageOf(c, "sign-in")) }] : []),
    ...(has("no_description") && c.can_change ? [{ id: "description", label: "Choose API description…", icon: BookOpen, onSelect: () => go(`${pageOf(c, "edit")}#description`) }] : []),
  ];
}

const WHERE: Record<string, string> = { file: "Set in the configuration file. Cannot be changed in the portal.", system: "This built-in connection cannot be changed." };

/** What can be done from a row. */
export interface RowDoing {
  testing: ReadonlySet<string>;
  test: (c: ListedConnection) => void;
  remove: (c: ListedConnection) => void;
  go: (path: string) => void;
}

export const columnsOf = (testing: ReadonlySet<string>, nameOf: (email: string) => string, noDatabase: boolean): ListColumn<ListedConnection>[] => [
  { id: "state", label: "Status", text: (c) => wordOf(c), cell: (c) => <StateCell connection={c} testing={testing.has(c.id)} />, width: 220, order: "text" },
  { id: "kind", label: "Type", text: (c) => kindLabel(c.kind), width: 110, order: "text" },
  { id: "address", label: "Address", text: (c) => bare(c.address), width: 170 },
  ...(noDatabase ? [] : [{ id: "projects", label: "Projects", text: sayProjects, width: 120 }]),
  { id: "tools", label: "Tools", text: (c) => (c.tools ? String(c.tools) : "None"), width: 70, order: "amount", number: true, hidden: true },
  { id: "added_by", label: "Added by", text: (c) => addedBy(c, nameOf), width: 140, hidden: true },
  { id: "changed", label: "Last changed", text: (c) => (c.updated_at ? sayWhen(new Date(c.updated_at)) : "Unknown"), cell: (c) => (c.updated_at ? <When at={c.updated_at} /> : "Unknown"), width: 120, order: "time", hidden: true },
];

export const rowOf = (c: ListedConnection, { testing, test, remove, go }: RowDoing): ListRow => ({
  id: c.id,
  name: c.name,
  href: inBase(pageOf(c)),
  onOpen: () => go(pageOf(c)),
  under: markdownToPlainText(c.description ?? "").slice(0, 160),
  line: testing.has(c.id) ? ["Testing"] : [wordOf(c), whyOf(c).slice(0, 160), `${kindLabel(c.kind)}${c.can_change ? "" : `, ${SET_IN[c.set_in].label.toLowerCase()}`}`].filter(Boolean),
  actions: [
    mending(c, go),
    [
      { id: "test", label: "Test", icon: Plug, reason: testing.has(c.id) ? "The connection is being tested." : undefined, onSelect: () => test(c) },
      { id: "edit", label: c.state === "refused" ? "Edit key or password…" : "Edit", icon: Pencil, reason: WHERE[c.can_change ? "" : c.set_in], onSelect: () => go(`${pageOf(c, "edit")}${c.state === "refused" ? "#sign-in" : ""}`) },
      { id: "name", label: "Copy name", icon: Copy, onSelect: () => copyText(c.name, "The name") },
    ],
  ],
  destructive: c.can_change ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => remove(c) }] : undefined,
});

type Choices = Pick<ReturnType<typeof useConnections>, "choices">;

export const filtersOf = (list: Choices, noDatabase: boolean): ListFilter[] => [
  { id: "kind", label: "Type", options: list.choices("kind", kindLabel).map((o) => ({ ...o, help: KINDS[o.value as ListedConnection["kind"]]?.help })) },
  { id: "state", label: "Status", options: list.choices("state", stateWord).sort((a, b) => Object.keys(STATES).indexOf(a.value) - Object.keys(STATES).indexOf(b.value)) },
  ...(noDatabase ? [] : [{ id: "project", label: "Project", options: list.choices("project", (v) => (v === "none" ? "No project" : undefined)) }]),
  { id: "set_in", label: "Source", options: list.choices("set_in", (v) => SET_IN[v as ListedConnection["set_in"]]?.label).map((o) => ({ ...o, help: SET_IN[o.value as ListedConnection["set_in"]]?.help })) },
  { id: "added_by", label: "Added by", options: list.choices("added_by") },
];
