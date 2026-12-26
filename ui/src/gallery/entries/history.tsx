import { useState } from "react";

import { History, type HistoryProps } from "@/components/ui/history";
import type { NamedPerson, Naming, Talk } from "@/components/ui/discussion";
import { did, type Actor, type HistoryEntry } from "@/lib/discussion";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const PEOPLE: (Actor & NamedPerson)[] = [
  { name: "Priya Shah", email: "priya.shah@example.com" },
  { name: "Marcus Webb", email: "marcus.webb@example.com" },
  { name: "Lena Fischer", email: "lena.fischer@example.com" },
  { name: "Lena Abara", email: "lena.abara@example.com", note: "has not signed in yet" },
  { name: "Sam Ortiz", email: "sam.ortiz@example.com" },
];
const [priya, marcus, lena] = PEOPLE as [Actor, Actor, Actor];
const you: Actor = { ...marcus, you: true };
const auto = (name: string): Actor => ({ name, kind: "automation" });
// One afternoon, so that the days and the lines are the same whenever this is read.
const NOW = new Date(2026, 11, 23, 16, 0);
const at = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000).toISOString();

const T0 = "Receipts.";
const T1 = "One row for each line on a receipt, from every open store. Returns are negative. Loaded every night at 2 AM.";
const T2 = "One row for each line on a receipt, from every open store and the web shop. Returns are negative. Loaded every hour.";

const TABLE: HistoryEntry[] = [
  { id: "t1", at: at(42), who: priya, kind: "text", did: did`changed the ${"description"}`, what: "description", before: T1, after: T2 },
  { id: "t2", at: at(190), who: { ...marcus, kind: "assistant" }, kind: "tags", did: did`changed the ${"tags"}`, what: "tags", before: "sales, weekly", after: "sales, receipts" },
  { id: "t3", at: at(1500), who: you, kind: "people", did: did`made ${"Priya Shah"} the owner`, what: "owner", before: "Marcus Webb", after: "Priya Shah" },
  { id: "t4", at: at(1530), who: you, kind: "text", did: did`added a ${"link"}`, what: "link", before: "", after: "How we count a sale" },
  { id: "t5", at: at(13 * 1440), who: lena, kind: "text", did: did`wrote the ${"description"}`, what: "description", before: T0, after: T1 },
  { id: "t6", at: at(20 * 1440), who: auto("Nightly catalog scan"), kind: "cols", did: did`found ${"2 new columns"}: channel, till_id` },
  { id: "t7", at: at(400 * 1440), who: auto("Nightly catalog scan"), kind: "cols", did: did`found this table` },
];
// Texts that are long are read when the entry is opened.
const READ_LATE: HistoryEntry[] = [{ id: "r1", at: at(42), who: priya, kind: "text", did: did`changed the ${"description"}`, what: "description", read: () => Promise.resolve({ before: T1, after: T2 }) }];
const KINDS = [{ value: "text", label: "Texts and links" }, { value: "tags", label: "Tags" }, { value: "people", label: "People" }, { value: "cols", label: "Columns" }];
const NONE = "Nothing has been changed yet. Every change to the text, the tags and the people is kept here.";

/** The first try is refused where `refuse` is set, as a dropped connection would. */
function useServer(refuse?: boolean) {
  const [tries, setTries] = useState(0);
  return () => new Promise<void>((done, fail) => setTimeout(() => {
    setTries(tries + 1);
    if (refuse && tries === 0) fail(new TypeError("Failed to fetch"));
    else done();
  }, 300));
}

function TableHistory({ refuse, readOnly, first = TABLE }: { refuse?: boolean; readOnly?: boolean; first?: HistoryEntry[] }) {
  const [entries, setEntries] = useState(first);
  const server = useServer(refuse);
  const current = (what: string) => entries.find((e) => e.what === what)?.after;
  const putBack = async (e: HistoryEntry) => {
    await server();
    setEntries((was) => [{ id: `n${was.length}`, at: at(0), who: you, kind: e.kind, did: did`restored the previous ${e.what!}`, what: e.what, before: current(e.what!), after: e.before }, ...was]);
  };
  return <History now={NOW} title="History" entries={entries} kinds={KINDS} none={NONE} current={current} onPutBack={readOnly ? undefined : putBack} />;
}

const WORK: HistoryEntry[] = [
  { id: "w1", at: at(25), who: you, kind: "talk", did: [], talk: { messages: [{ id: "m1", at: at(25), who: you, text: "The till at the back door still sends its numbers twice. @priya.shah(example.com), can you look before Friday?" }] } },
  { id: "w2", at: at(70), who: priya, kind: "state", did: did`moved it to ${"To Do"}`, what: "state", before: "Backlog", after: "To Do" },
  { id: "w3", at: at(75), who: priya, kind: "field", did: did`set the date to ${"December 30"}`, what: "date", before: "", after: "December 30" },
  { id: "w4", at: at(1600), who: { ...priya, kind: "assistant" }, kind: "link", did: did`linked the automation ${"Nightly store report"}`, opens: { label: "Nightly store report", href: "#nightly-store-report" } },
  { id: "w5", at: at(1660), who: lena, kind: "talk", did: [], talk: { resolved: { who: lena, at: at(1660) }, messages: [{ id: "m2", at: at(1700), who: lena, text: "Does this include the web shop?" }, { id: "m3", at: at(1680), who: priya, text: "No, it has its own table. I will say so in the description." }, { id: "m4", at: at(1660), who: lena, text: "Good, thank you." }] } },
  { id: "w6", at: at(2900), who: you, kind: "field", did: did`gave it to ${"Priya Shah"}`, what: "person", before: "", after: "Priya Shah" },
  { id: "w7", at: at(2905), who: you, kind: "state", did: did`created this work item` },
];

function useNames(): { naming: Naming; names: Record<string, string> } {
  const [query, setQuery] = useState<string | null>(null);
  const word = (query ?? "").toLowerCase();
  const people = query === null ? [] : PEOPLE.filter((p) => p.name!.toLowerCase().split(" ").some((w) => w.startsWith(word)));
  return { naming: { people, onNaming: setQuery }, names: Object.fromEntries(PEOPLE.map((p) => [p.email, p.name!])) };
}

function WorkHistory({ refuse }: { refuse?: boolean }) {
  const [entries, setEntries] = useState(WORK);
  const named = useNames();
  const server = useServer(refuse);
  const talk: Talk = {
    ...named,
    mayResolve: () => true,
    onPost: async (text, id) => {
      await server();
      const said = { id: `m${Date.now()}`, at: at(0), who: you, text };
      setEntries((was) => {
        const old = was.find((e) => e.id === id);
        const next: HistoryEntry = { id: old?.id ?? `c${was.length}`, at: said.at, who: you, kind: "talk", did: [], talk: { messages: [...(old?.talk?.messages ?? []), said] } };
        return [next, ...was.filter((e) => e !== old)];
      });
    },
    onResolve: async (id) => {
      await server();
      setEntries((was) => was.map((e) => (e.id === id ? { ...e, talk: { messages: e.talk!.messages, resolved: { who: you, at: at(0) } } } : e)));
    },
  };
  return <History now={NOW} title="Comments and history" entries={entries} none="No changes yet." kinds={[{ value: "talk", label: "Comments" }, { value: "state", label: "State" }, { value: "field", label: "Dates and people" }, { value: "link", label: "Links" }]} talk={talk} />;
}

const run = (i: number, who = auto("The schedule"), status = "Done", why = `${39 + (i % 9)} s`): HistoryEntry => ({
  id: `r${i}`, at: at(12 + i * 30), who, kind: status === "Done" ? "ok" : status === "Failed" ? "bad" : "some", did: who.kind === "automation" ? did`started it` : did`started it by hand`,
  status, why, same: status === "Done" && who.kind === "automation" ? "done" : undefined, together: (n) => did`started it ${String(n)} times, all done`, opens: { label: "the run", href: `#run-${i}` },
});
const RUNS = Array.from({ length: 64 }, (_, i) => (i === 3 ? run(i, undefined, "Failed", "the warehouse did not answer") : i === 5 ? run(i, priya) : i === 40 ? run(i, undefined, "Completed with problems", "2 stores sent nothing") : run(i)));
const RUN_KINDS = [{ value: "ok", label: "Done" }, { value: "some", label: "Completed with problems" }, { value: "bad", label: "Failed" }];

function Runs({ refuse }: { refuse?: boolean }) {
  const [entries, setEntries] = useState(RUNS);
  const server = useServer(refuse);
  const older = async () => {
    await server();
    setEntries((was) => [...was, ...Array.from({ length: 10 }, (_, i) => run(was.length + i, priya))]);
  };
  return <History now={NOW} title="Runs" entries={entries} kinds={RUN_KINDS} none="It has not run yet." older={entries.length < 80 ? older : undefined} end="Runs are kept for a year. Older ones were deleted." />;
}

function Fresh() {
  const [entries, setEntries] = useState(TABLE.slice(1));
  const show = () => setEntries(TABLE);
  return <History now={NOW} title="History" entries={entries} kinds={KINDS} none={NONE} fresh={{ count: entries.length === TABLE.length ? 0 : 1, onShow: show }} />;
}

const LONGEST: HistoryEntry[] = [
  { id: "l1", at: at(3), who: { name: LONG_NAME, email: `${LONG_WORD}@example.com` }, kind: "text", did: did`renamed it to ${LONG_WORD}`, why: LONG_NAME, what: "name", before: LONG_NAME, after: `${LONG_NAME} ${LONG_WORD}` },
  { id: "l2", at: at(9), who: { name: LONG_WORD, kind: "assistant" }, kind: "tags", did: did`changed the ${"tags"}`, what: "tags", before: "a", after: Array.from({ length: 20 }, (_, i) => `tag-${i}`).join(", ") },
];

const plain = (props: Partial<HistoryProps>) => <History now={NOW} title="History" entries={[]} kinds={KINDS} none={NONE} {...props} />;

export const history: GalleryEntry = {
  id: "history-and-discussion",
  title: "History and discussion",
  covers: ["history", "discussion"],
  use: "What happened to one thing, on its page. Where people also talk about it, comments stand among the changes.",
  avoid: "Not for comments about a passage of something people read: use the feedback panel. Not for a text with numbered versions to compare. Not when people sort, choose several or need columns: use a list.",
  specimens: [
    { name: "A table: its history", show: () => <div className="w-full"><TableHistory /></div> },
    { name: "Putting back is refused once", show: () => <div className="w-full"><TableHistory refuse first={TABLE.slice(0, 3)} /></div> },
    { name: "A work item: comments and history", show: () => <div className="w-full"><WorkHistory /></div> },
    { name: "Posting is refused once", show: () => <div className="w-full"><WorkHistory refuse /></div> },
    { name: "An automation: its runs", show: () => <div className="w-full"><Runs refuse /></div> },
    { name: "New while you read", show: () => <div className="w-full"><Fresh /></div> },
    { name: "Someone who can only read, longest", show: () => <div className="w-full"><TableHistory readOnly first={LONGEST} /></div> },
    { name: "Before and after are read when it is opened", show: () => <div className="w-full">{plain({ entries: READ_LATE })}</div> },
    { name: "One", show: () => <div className="w-full">{plain({ entries: TABLE.slice(6) })}</div> },
    { name: "None", show: () => <div className="w-full">{plain({})}</div> },
    { name: "Loading", show: () => <div className="w-full">{plain({ loading: true })}</div> },
    { name: "Did not load", show: () => <div className="w-full">{plain({ failed: true, onRetry: () => {} })}</div> },
  ],
};
