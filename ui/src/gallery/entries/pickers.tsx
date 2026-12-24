import { useState, type ReactNode } from "react";
import { Clock, FileText, Folder, Hash, IdCard, KeyRound, Lock, Mail, Plug, Table2, Tag, Webhook } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/form";
import { Picker, PickManyField, PickOneField } from "@/components/ui/picker";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const NAMES = ["Priya Shah", "Jordan Lee", "Sam Ortiz", "Alex Rivera", "Zoë Ångström-Núñez", "陈晓明", "ليلى حداد", "Q", "Lena Fischer", "Marcus Webb", "Ada Brandt", "Ben Brandt", "Chidi Okafor", "Dana Reyes"];
const JOBS = ["Analyst", "Engineer", "Store manager", "Finance"];
const address = (name: string, i: number) => (/^[\x20-\x7e]+$/.test(name) ? `${name.toLowerCase().replace(/ /g, ".")}@example.com` : `person${i}@example.com`);
const person = (name: string, i: number): PickItem => ({ id: address(name, i), name, email: address(name, i), detail: `${address(name, i)} · ${JOBS[i % 4]}`, group: "People" });

const people: PickItem[] = [
  ...NAMES.map(person),
  { id: "tablet@example.com", name: "tablet@example.com", email: "tablet@example.com", detail: "Has not set a name", group: "People" },
  { ...person("Maximiliana-Theodora Featherstonehaugh-Cholmondeley van der Westerlaken-Oudekerk", 40), id: "long" },
];
const crowd = Array.from({ length: 1200 }, (_, i) => person(`Store ${String(i + 1).padStart(4, "0")}`, i));
const personas: PickItem[] = [["Analyst", 24], ["Engineer", 18], ["Store manager", 412], ["Finance", 9], ["Administrator", 3]].map(([name, n]) => ({ id: `persona:${name}`, name: String(name), detail: plural(Number(n), "person", "people"), group: "Personas", icon: IdCard }));
const channels: PickItem[] = [
  { id: "c:store-ops", name: "store-ops", detail: "Slack · 41 people", group: "Channels", icon: Hash },
  { id: "c:finance-weekly", name: "finance-weekly", detail: "Email · 9 people", group: "Channels", icon: Mail },
  { id: "c:till", name: "till-system", detail: "Webhook", group: "Channels", icon: Webhook },
  { id: "c:old", name: "old-workspace", detail: "Slack", group: "Channels", icon: Hash, reason: "Disconnected" },
];
const MAIL = /^[^\s@<>,;]+@[^\s@<>,;]+\.[^\s@<>,;]{2,}$/;
const told: PickSource = {
  word: ["person, persona or channel", "people, personas and channels"],
  placeholder: "Search people, personas and channels",
  items: [...people, ...personas, ...channels],
  recent: ["persona:Administrator", "c:store-ops", "priya.shah@example.com"],
  accept: (text) => (MAIL.test(text) ? { id: `m:${text.toLowerCase()}`, name: text, icon: Mail, detail: "Not in the portal. They receive the email but cannot open the linked item.", fresh: "Outside the portal" } : null),
  hint: "Someone who is not in the portal? Type their whole email address.",
};
const connections: PickSource = {
  word: ["connection", "connections"],
  placeholder: "Search connections",
  oneWord: true,
  recent: ["warehouse", "store-app"],
  items: [
    { id: "warehouse", name: "warehouse", detail: "Trino", group: "Trino", icon: Plug },
    { id: "old-warehouse", name: "old-warehouse", detail: "Trino · Off", group: "Trino", icon: Plug, reason: "Turned off", more: "Turned off by Alex Rivera on December 2" },
    { id: "store-app", name: "store-app", detail: "Application database", group: "Application database", icon: Plug },
    { id: "github", name: "github", detail: "API · Sign-in needed", group: "API", icon: Plug, reason: "Someone has to sign in to it again on its page" },
    { id: LONG_WORD, name: LONG_WORD, detail: "Trino", group: "Trino", icon: Plug },
  ],
};
const tagItem = (name: string, n?: number): PickItem => ({ id: `t:${name.toLowerCase()}`, name, icon: Tag, detail: n === undefined ? undefined : plural(n, "item") });
const tags: PickSource = {
  word: ["tag", "tags"],
  placeholder: "Search tags, or type a new one",
  items: [tagItem("weekly", 41), tagItem("sales", 212), tagItem("stores", 96), tagItem("returns", 18), tagItem("needs a review by the regional operations team before it is shared with any store", 3), ...Array.from({ length: 400 }, (_, i) => tagItem(`campaign-${String(i + 1).padStart(4, "0")}`, i % 40))],
  recent: ["t:weekly", "t:sales", "t:stores"],
  recentTitle: "Used most",
  create: { label: "Create the tag", make: (name) => ({ ...tagItem(name), fresh: "New" }) },
  whenEmpty: "Type a word to make the first one.",
};
const tables: PickSource = {
  word: ["table", "tables"],
  placeholder: "Search tables by name or what they hold",
  oneWord: true,
  items: ["sales", "stock", "finance"].flatMap((s) => ["receipts", "returns", "visitors", "deliveries", "pricing"].flatMap((w) => ["daily", "weekly"].map((x) => ({ id: `${s}.${w}_${x}`, name: `${w}_${x}`, detail: `warehouse / ${s} · One row per store and day`, group: `warehouse / ${s}`, icon: Table2 })))),
};
const folders: PickSource = {
  word: ["folder", "folders"],
  placeholder: "Search folders",
  items: [["Policies", "14 items"], ["Safety", "In Policies"], ["Finance", "31 items"], [LONG_NAME, "In Operations"]].map(([name, detail]) => ({ id: name!, name: name!, detail, icon: Folder })),
};
const secrets: PickSource = {
  word: ["secret", "secrets"],
  placeholder: "Search secrets",
  items: [{ id: "sign", name: "warehouse-signing-key", detail: "Changed 12 days ago · used by 2 webhooks", icon: KeyRound }],
  add: { label: "Store a new secret", onSelect: () => {} },
};
/** A list the server searches, and answers after a moment. */
const far: PickSource = {
  word: ["person", "people"],
  placeholder: "Search by name or email",
  search: async (text) => {
    await new Promise((done) => setTimeout(done, 250));
    if (text === "fail") throw new Error("offline");
    const found = crowd.filter((p) => `${p.name} ${p.email}`.toLowerCase().includes(text.toLowerCase()));
    return { items: found.slice(0, 50), total: found.length };
  },
};
const none = (word: [string, string], more: Partial<PickSource>): PickSource => ({ word, placeholder: `Search ${word[1]}`, items: [], ...more });

function Held<T>({ start, children }: { start: T; children: (value: T, set: (v: T) => void) => ReactNode }) {
  const [value, set] = useState(start);
  return <div className="w-full max-w-lg">{children(value, set)}</div>;
}
const many = (field: (value: string[], set: (v: string[]) => void) => ReactNode, start: string[] = []) => <Held start={start}>{field}</Held>;
const one = (field: (value: string | null, set: (v: string | null) => void) => ReactNode, start: string | null = null) => <Held start={start}>{field}</Held>;

const kindOf = (i: PickItem) => (i.group === "Channels" ? "channel" : i.group === "Personas" ? "persona" : "person");
const sayTold = (items: PickItem[]) => {
  const n = (kind: string) => items.filter((i) => kindOf(i) === kind).length;
  const parts = [n("person") && plural(n("person"), "person", "people"), n("persona") && `everyone with ${plural(n("persona"), "persona")}`, n("channel") && plural(n("channel"), "channel")].filter(Boolean);
  return parts.length ? `Tells ${parts.join(", ").replace(/, ([^,]*)$/, " and $1")}.` : "Tells nobody.";
};

function Told() {
  const [who, setWho] = useState(["persona:Administrator", "c:store-ops", "priya.shah@example.com"]);
  const [items, setItems] = useState<PickItem[]>([personas[4]!, channels[0]!, people[0]!]);
  const [only, setOnly] = useState<string[]>([]);
  const [sent, setSent] = useState(false);
  return (
    <Form aria-label="Run failures" className="w-full max-w-lg" onSubmit={() => setSent(true)}>
      <PickManyField label="Who is told" required missing="Choose at least one person, persona or channel, or nobody hears about a failure." help="Up to 50 people, 20 personas and 10 channels. A persona means everyone who has it, now or later." source={told} value={who} onChange={(ids, chosen) => { setWho(ids); setItems(chosen); setSent(false); }} limit={(all) => (all.filter((i) => kindOf(i) === "channel").length > 10 ? "Up to 10 channels. Remove one to go on." : "")} note={sayTold(items)} />
      <PickManyField label="Only for these connections" help="Leave empty to be told about automations on every connection." empty="Every connection" source={connections} value={only} onChange={setOnly} />
      <div className="flex items-center gap-2"><Button type="submit">Save</Button>{sent && <span role="status">Saved</span>}</div>
    </Form>
  );
}

const left: PickItem = { id: "left", name: "Morgan Bell", email: "morgan.bell@example.com", trouble: "has left, and is not told anything" };
const cut: PickItem = { id: "cut", name: "old-workspace", icon: Hash, trouble: "is disconnected, so nothing reaches it" };
const unseen: PickItem = { id: "unseen", name: "An item you cannot see", icon: Lock, trouble: "was added by someone else, and stays unless you remove it", minor: true };
const file: PickItem = { id: "file", name: "Opening checklist.pdf", detail: "Resource · In Store openings", icon: FileText };

export const pickers: GalleryEntry = {
  id: "pickers",
  title: "Pickers",
  covers: ["picker", "picker-box", "picker-list", "picker-browse", "picker-item", "picker-tree"],
  use: "Every value that comes from the portal: people, personas, connections, tables, folders, tags and items. It opens with something useful, finds by any word, takes a pasted list, and keeps what was typed until it is chosen or cleared.",
  avoid: "Up to about six fixed choices that never grow, such as a role: use a menu or radio buttons. For free text, use a text field.",
  specimens: [
    { name: "Who is told in an alert", show: () => <Told /> },
    {
      name: "One value",
      show: () => (
        <>
          {one((v, set) => <PickOneField label="Owner" required missing="Choose an owner. Every asset has one." help="The owner can share, change and delete it." source={{ ...far, search: undefined, items: people, recent: ["priya.shah@example.com"] }} value={v} onChange={set} />, "jordan.lee@example.com")}
          {one((v, set) => <PickOneField label="Source files are in" empty="No folder" help="People who open the asset get a link to this folder in Resources." source={folders} value={v} onChange={set} />, "Finance")}
          {one((v, set) => <PickOneField label="Table" required missing="Choose a table." source={tables} value={v} onChange={set} />)}
          {one((v, set) => <PickOneField label="Signing secret" empty="Not checked" help="Requests signed with anything else are refused." source={secrets} value={v} onChange={set} />)}
        </>
      ),
    },
    {
      name: "Tags, and a limit",
      show: () => (
        <>
          {many((v, set) => <PickManyField label="Tags" max={5} help="Up to 5. Tags are shared, so choose one that exists where you can." source={tags} value={v} onChange={set} />, ["t:weekly", "t:sales"])}
          {many((v, set) => <PickManyField label="More than it holds" max={20} source={tags} value={v} onChange={set} />, Array.from({ length: 22 }, (_, i) => `t:campaign-${String(i + 1).padStart(4, "0")}`))}
        </>
      ),
    },
    {
      name: "Changed since it was chosen",
      show: () => (
        <>
          {many((v, set) => <PickManyField label="Told before" source={told} known={[left, cut]} value={v} onChange={set} />, ["left", "cut", "persona:Administrator"])}
          {one((v, set) => <PickOneField label="Owned by" required source={told} known={[{ ...left, trouble: "has left, so nobody can share or delete this. Choose a new owner" }]} value={v} onChange={set} />, "left")}
          {many((v, set) => <PickManyField label="Related items" source={none(["item", "items"], {})} known={[unseen, file]} value={v} onChange={set} />, ["unseen", "file"])}
        </>
      ),
    },
    {
      name: "A list the server searches",
      show: () => (
        <>
          {many((v, set) => <PickManyField label="People" help="Type fail to see it fail." source={far} value={v} onChange={set} />)}
          <Held<string[]> start={[]}>{(v, set) => <Picker label="Add people" empty="Add people" source={far} many value={v} onChange={set} />}</Held>
        </>
      ),
    },
    {
      name: "Loading, failed and empty",
      show: () => (
        <>
          {many((v, set) => <PickManyField label="Still loading" source={none(["tool", "tools"], { loading: true })} value={v} onChange={set} />)}
          {many((v, set) => <PickManyField label="Did not load" source={none(["tool", "tools"], { failed: true, onRetry: () => {} })} value={v} onChange={set} />)}
          {many((v, set) => <PickManyField label="No tags yet" source={{ ...tags, items: [] }} value={v} onChange={set} />)}
        </>
      ),
    },
    {
      name: "Off, refused and read only",
      show: () => (
        <>
          {one((v, set) => <PickOneField label="Column" required reason="Choose a connection first." source={tables} value={v} onChange={set} />)}
          {one((v, set) => <PickOneField label="Time zone" reason="Set by your administrator." source={none(["time zone", "time zones"], {})} known={[{ id: "ch", name: "Chicago", detail: "America · Central · UTC-06:00", icon: Clock }]} value={v} onChange={set} />, "ch")}
          {one((v, set) => <PickOneField label="Runs as" required error="This persona was deleted a moment ago. Choose another." source={none(["persona", "personas"], { items: personas })} value={v} onChange={set} />, "persona:Finance")}
          <div className="w-full max-w-lg"><PickManyField label="People told" readOnly source={told} known={[left]} value={["persona:Administrator", "left", "long"]} onChange={() => {}} note="Only an administrator can change this." /></div>
        </>
      ),
    },
  ],
};
