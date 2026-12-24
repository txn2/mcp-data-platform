import { useState } from "react";
import { FileText, IdCard } from "lucide-react";

import { AccessPanel, type AccessPanelProps } from "@/components/ui/access";
import { AccessCheck, AccessSummary, type AccessVerdict } from "@/components/ui/access-check";
import { AccessOpen, type OpenPlace } from "@/components/ui/access-open";
import { AccessRequests, type AskedAccess } from "@/components/ui/access-request";
import type { Access, AccessRole } from "@/lib/access";
import type { PickItem, PickSource } from "@/lib/picker";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const TEAM: AccessRole[] = [
  { value: "lead", label: "Lead", help: "Adds and removes people, changes the settings, deletes it", changes: true, needed: "a lead" },
  { value: "member", label: "Member", help: "Adds and changes work, data and pages", changes: true },
  { value: "viewer", label: "Viewer", help: "Opens everything and comments" },
];
const SITE: AccessRole[] = [
  { value: "edit", label: "Can edit", help: "Changes the site and releases it", changes: true },
  { value: "view", label: "Can open", help: "Opens staging and the public site, and comments" },
];

const wait = () => new Promise<void>((done) => setTimeout(done, 500));
const fail = async () => {
  await wait();
  throw new Error("The connection dropped.");
};
const mail = (name: string) => `${name.toLowerCase().replace(/ /g, ".")}@example.com`;
const person = (name: string, role: string, more: Partial<Access> = {}): Access => ({ id: mail(name), kind: "person", name, email: mail(name), role, ...more });
const persona = (name: string, people: number, role: string, more: Partial<Access> = {}): Access => ({ id: `persona:${name}`, kind: "persona", name, people, role, ...more });
const retail = { what: "the project", name: "Retail", href: "#retail", onOpen: () => {} };
const you = person("Priya Shah", "lead", { you: true });
const typical: Access[] = [
  you,
  person("Jordan Lee", "member"),
  person("Lena Fischer", "member"),
  { id: "warehouse.tablet@example.com", kind: "person", email: "warehouse.tablet@example.com", role: "viewer" },
  persona("Store manager", 412, "viewer"),
  person("Alex Rivera", "lead", { via: retail }),
  persona("Analyst", 24, "viewer", { via: retail }),
];
const longest: Access[] = [
  you,
  person("Maximiliana-Theodora Featherstonehaugh-Cholmondeley van der Westerlaken-Oudekerk", "member"),
  { id: "word", kind: "person", name: LONG_WORD, email: `${LONG_WORD}@example.com`, role: "viewer" },
  { id: "layla@example.com", kind: "person", name: "ليلى حداد", email: "layla@example.com", role: "viewer" },
  { id: "dana@partner.example", kind: "guest", email: "dana@partner.example", role: "viewer" },
  { id: "marcus@example.com", kind: "invited", email: "marcus@example.com", role: "viewer" },
  person("Alex Rivera", "lead", { via: { ...retail, name: LONG_NAME } }),
];
const crowd: Access[] = [you, ...Array.from({ length: 229 }, (_, i) => person(`Store ${String(i + 1).padStart(3, "0")}`, i % 5 ? "viewer" : "member"))];

const directory: PickItem[] = [
  ...["Priya Shah", "Jordan Lee", "Sam Ortiz", "Zoë Ångström-Núñez", "Marcus Webb"].map((name) => ({ id: mail(name), name, email: mail(name), detail: mail(name), group: "People" })),
  ...["Analyst", "Engineer", "Store manager"].map((name) => ({ id: `persona:${name}`, name, detail: "Persona", group: "Personas", icon: IdCard })),
];
const people: PickSource = { word: ["person or persona", "people and personas"], placeholder: "Search people and personas", items: directory };

const losing = (a: Access) => [
  `${a.you ? "You" : "They"} can no longer open this project, its 4 sites and its 12 automations.`,
  `If ${a.you ? "you" : "they"} have Store manager or Analyst, ${a.you ? "you" : "they"} can still open it that way.`,
  `What ${a.you ? "you" : "they"} made here stays.`,
];

function Panel({ start, fails = false, ...props }: Partial<AccessPanelProps> & { start: Access[]; fails?: boolean }) {
  const [list, setList] = useState(start);
  const save = (next: (l: Access[]) => Access[]) => async () => {
    if (fails) return fail();
    await wait();
    setList(next);
  };
  return (
    <AccessPanel
      title="Team"
      what="this project"
      list={list}
      roles={TEAM}
      canChange
      losing={losing}
      add={{ source: people, onAdd: (items, role) => save((l) => [...items.map((i): Access => ({ id: i.id, kind: i.email ? "person" : "persona", name: i.name, email: i.email, role })), ...l])() }}
      onRole={(a, role) => save((l) => l.map((x) => (x.id === a.id && !x.via ? { ...x, role } : x)))()}
      onRemove={(a) => save((l) => l.filter((x) => x.id !== a.id || x.via))()}
      onPutBack={(a) => save((l) => [...l, a])()}
      {...props}
    />
  );
}

function Site({ fails = false }: { fails?: boolean }) {
  const [places, setPlaces] = useState<OpenPlace[]>([
    { id: "staging", name: "Staging", called: "staging", address: "staging.store-finder.example.com", to: "people" },
    { id: "live", name: "Public site", called: "the public site", address: "store-finder.example.com", to: "signin" },
  ]);
  const change = async (place: OpenPlace, to: OpenPlace["to"]) => {
    if (fails) return fail();
    await wait();
    setPlaces((l) => l.map((p) => (p.id === place.id ? { ...p, to } : p)));
  };
  return (
    <AccessOpen
      title={fails ? "Who can open the site, when saving fails" : "Who can open the site"}
      places={places}
      canChange
      onChange={change}
      exposes={() => ["14 pages, with the names and phone numbers of 41 store managers on “Stores”", "2 forms anyone can send", "Numbers from 1 table: warehouse.stores"]}
      onVisit={() => {}}
    />
  );
}

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const asks: AskedAccess[] = [
  { id: "1", name: "Sam Ortiz", email: "sam.ortiz@example.com", persona: "Engineer", item: { kind: "Asset", name: "Weekly sales by store" }, at: ago(35), message: "I take over the weekly call from Lena in January and need the numbers." },
  { id: "2", name: "Zoë Ångström-Núñez", email: "zoe@example.com", persona: "Analyst", item: { kind: "Project", name: "Store numbers" }, at: ago(1500) },
  { id: "3", email: "dana@partner.example", guest: true, item: { kind: "Asset", name: LONG_NAME }, at: ago(3000), message: `Dana from the printing company. ${"I only need the last page. ".repeat(8)}` },
];

function Requests({ start, fails, tellsWhy }: { start: AskedAccess[]; fails?: boolean; tellsWhy?: boolean }) {
  const [list, setList] = useState(start);
  return (
    <AccessRequests
      requests={list}
      tellsWhy={tellsWhy}
      onDecide={async (r) => {
        if (fails) return fail();
        await wait();
        setList((l) => l.filter((x) => x.id !== r.id));
      }}
    />
  );
}

const planner: PickItem = { id: "planner", name: "Shift planner", detail: "Application · In Store openings", icon: FileText };
const things: PickItem[] = [planner, { id: "weekly", name: "Weekly sales by store", detail: "Asset", icon: FileText }];
const VERDICTS: Record<string, AccessVerdict> = {
  planner: { opens: true, reasons: [{ what: "Everyone in the persona", name: "Analyst", href: "#analyst", onOpen: () => {} }, { what: "Shared with them by Priya Shah", name: "Share settings", href: "#share", onOpen: () => {} }] },
  weekly: { opens: false, reasons: [] },
};

function Check({ start, failed }: { start: PickItem | null; failed?: boolean }) {
  const [item, setItem] = useState(start);
  return <AccessCheck who="Jordan Lee" source={{ word: ["item", "items"], placeholder: "Search everything", items: things }} item={item} onItem={setItem} verdict={item ? VERDICTS[item.id] : undefined} failed={failed} onRetry={() => {}} onShare={() => {}} />;
}

export const accessAndSharing: GalleryEntry = {
  id: "access-and-sharing",
  title: "Access and sharing",
  covers: ["access", "access-add", "access-check", "access-open", "access-questions", "access-request", "access-role", "access-row"],
  use: "On the page of something people work in for a long time: a project, a site, an automation. The answer is one sentence at the top, and access that comes from somewhere else stands in the same list.",
  avoid: "For one thing that is sent to someone, or a link: the share dialog. For what a persona may use, by name: allow and deny rules.",
  specimens: [
    { name: "A project’s team", show: () => <Panel start={typical} /> },
    { name: "Only you", show: () => <Panel title="Your team" start={[you]} /> },
    { name: "Longest names, a guest and someone invited", show: () => <Panel title="A team with long names" start={longest} /> },
    { name: "230 people", show: () => <Panel title="A large team" start={crowd} /> },
    { name: "Read only", show: () => <Panel title="A team you are not on" start={typical.map((a) => ({ ...a, you: false }))} canChange={false} readOnly="Only a lead can add or remove people." /> },
    { name: "Loading", show: () => <Panel title="Team, loading" start={[]} loading /> },
    { name: "Did not load", show: () => <Panel title="Team, not loaded" start={[]} failed onRetry={() => {}} /> },
    { name: "Every change fails", show: () => <Panel title="Team, when saving fails" start={typical} fails /> },
    { name: "A site: who can open each address", show: () => <Site /> },
    { name: "A site, when saving fails", show: () => <Site fails /> },
    { name: "A site’s people, with an owner", show: () => <Panel title="People with access" what="staging" anyone="Anyone with an account here" roles={SITE} onHandOver={() => {}} start={[{ ...you, role: "edit", owner: true }, person("Jordan Lee", "edit"), person("Q", "view")]} /> },
    { name: "Requests for access", show: () => <Requests start={asks} tellsWhy /> },
    { name: "One request, and it cannot be saved", show: () => <Requests start={asks.slice(0, 1)} fails /> },
    { name: "Nobody is waiting", show: () => <Requests start={[]} /> },
    { name: "One person: what they can open", show: () => <AccessSummary who="Jordan Lee" items={214} tools={31} ofTools={34} personas={[{ name: "Analyst", from: "From your sign-in system: role data-analysts" }, { name: "Store manager", from: "Given here by Alex Rivera, November 3", onTake: () => {} }]} /> },
    { name: "Someone without a persona", show: () => <AccessSummary who="Q" items={0} tools={0} ofTools={34} personas={[]} /> },
    { name: "They can open it, for two reasons", show: () => <Check start={planner} /> },
    { name: "They cannot", show: () => <Check start={things[1]!} /> },
    { name: "Nothing chosen", show: () => <Check start={null} /> },
    { name: "The answer did not load", show: () => <Check start={planner} failed /> },
  ],
};
