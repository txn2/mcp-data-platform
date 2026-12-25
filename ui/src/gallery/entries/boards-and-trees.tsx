import { useRef, useState } from "react";
import { Archive, BookOpen, CalendarDays, Check, CircleAlert, FileText, Globe, LayoutGrid, MessageSquareText, Table, Trash2, Zap } from "lucide-react";

import { Board, type BoardCard, type BoardColumn } from "@/components/ui/board";
import { Sections, type SectionInfo, type SectionItem } from "@/components/ui/board-sections";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { Tree, type TreeProps } from "@/components/ui/tree";
import { Who } from "@/components/ui/values";
import type { Move, Notify } from "@/lib/boardMoves";
import { put, type Placed } from "@/lib/boardOrder";
import type { TreeNode } from "@/lib/treeOrder";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

/** Stands in for the message at the foot of the portal. */
function useNotice() {
  const [said, setSaid] = useState<{ text: string; undo?: () => void } | null>(null);
  const notify: Notify = (text, undo) => setSaid({ text, undo });
  const notice = said && (
    <p className="flex flex-wrap items-center gap-2 pt-2" role="status">
      {said.text}
      {said.undo && <Button variant="outline" onClick={() => { said.undo!(); setSaid(null); }}>Undo</Button>}
    </p>
  );
  return { notify, notice, open: (what: string) => setSaid({ text: `This would open “${what}”.` }) };
}

/** The answer takes a while, and for as long as a test holds it back with data-hold on the page. */
const wait = async () => {
  do await new Promise((done) => setTimeout(done, 300));
  while ("hold" in document.documentElement.dataset);
};

/** Stands in for the server: it takes a while, and says no to the first move when asked to. */
function useOrder<T extends Placed>(start: T[], refuses?: string) {
  const [items, setItems] = useState(start);
  const no = useRef(refuses);
  const save = async (change: (items: T[]) => T[]) => {
    await wait();
    const why = no.current;
    no.current = undefined;
    if (why) throw new Error(why);
    setItems(change);
  };
  return { items, setItems, save, onMove: (m: Move) => save((all) => put(all, m.id, m.to)) };
}

const BUSY = "Jordan Lee changed its day a moment ago, so look at it first.";
const TITLES = ["Count the till at the back door once", "Ask the stores for their Christmas hours", "Show returns beside sales", "Add the web shop to the weekly numbers", "Explain how gift cards are counted", "Find out why Old Mill is always late", "New column for the channel", "Send the report before eight", "Replace the old store list", "Check the numbers of Station Square"];
const PEOPLE = ["Priya Shah", "Jordan Lee", "Lena Fischer", "Marcus Webb", "", "Sam Ortiz"];
const WORK: BoardColumn[] = [{ id: "backlog", title: "Backlog" }, { id: "todo", title: "To Do" }, { id: "blocked", title: "Blocked" }, { id: "closed", title: "Closed" }];
const STAGES: BoardColumn[] = [{ id: "none", title: "No stage" }, { id: "idea", title: "Idea" }, { id: "plan", title: "Planned" }, { id: "open", title: "Open" }, { id: "appr", title: "Signed off", lock: "Items move here only after approval." }];
const IN = ["todo", "backlog", "todo", "backlog", "blocked", "todo", "closed", "backlog", "blocked", "todo", "backlog"];

const LINES: Record<string, BoardCard["lines"]> = {
  blocked: [{ icon: CircleAlert, text: "Waits for the new till software", warn: true }],
  closed: [{ icon: Check, text: "Done" }],
};

function titleOf(i: number, long?: boolean): string {
  if (long && i % 4 === 0) return LONG_NAME;
  if (long && i === 1) return LONG_WORD;
  return `${TITLES[i % 10]}${i > 9 ? `, part ${Math.floor(i / 10 + 1)}` : ""}`;
}

function cardsOf(n: number, long?: boolean): BoardCard[] {
  return Array.from({ length: n }, (_, i) => {
    const column = IN[i % 11]!;
    const who = PEOPLE[i % 6]!;
    return {
      id: `c${i}`, in: column, code: `STORE-${41 + i}`,
      title: titleOf(i, long),
      lines: LINES[column],
      foot: <>{who ? <Who name={who} email={`${who.split(" ")[0]!.toLowerCase()}@example.com`} /> : "Nobody yet"}{i % 3 === 0 && <span className={i % 2 ? "text-destructive" : ""}>{i % 2 ? "Was due Dec 18" : "Dec 30"}</span>}</>,
    };
  });
}

/** What a blocked item waits for: a question of the page, asked before the card moves. */
function useBlockedQuestion() {
  const [asked, setAsked] = useState<{ answer: (reason: string | null) => void } | null>(null);
  const [reason, setReason] = useState("");
  const settle = (value: string | null) => { asked?.answer(value); setAsked(null); setReason(""); };
  const ask = () => new Promise<string | null>((answer) => setAsked({ answer }));
  const question = (
    <Sheet
      open={asked !== null}
      kind="small"
      title="Reason it is blocked"
      dirty={reason !== ""}
      onClose={() => settle(null)}
      onSubmit={() => settle(reason)}
      footer={<><Button type="button" variant="outline" onClick={() => settle(null)}>Leave it where it was</Button><Button type="submit">Move to Blocked</Button></>}
    >
      <TextAreaField label="What it waits for" required max={500} value={reason} onChange={setReason} />
    </Sheet>
  );
  return { ask, question };
}

/** What a page can do with its cards itself, and what went wrong with the first of them. */
function OwnActions() {
  const [wrong, setWrong] = useState(true);
  const { notify, notice, open } = useNotice();
  const cards = cardsOf(4).map((c, i): BoardCard => ({
    ...c,
    actions: [
      { id: "day", label: "Set a day…", icon: CalendarDays, onSelect: () => open("the day") },
      { id: "archive", label: "Archive…", icon: Archive, reason: c.in === "todo" ? "Only from Closed or Backlog" : undefined, onSelect: () => open("the archive") },
    ],
    remark: wrong && i === 0 ? { text: "It is closed, but your note was not saved.", onOk: () => setWrong(false) } : undefined,
  }));
  return <div className="w-full min-w-0"><Board label="Work with actions" columns={WORK} cards={cards} startAt="todo" onOpen={open} notify={notify} />{notice}</div>;
}

function Work({ n = 11, long, refuses, readOnly, only, label = "Work" }: { n?: number; long?: boolean; refuses?: boolean; readOnly?: boolean; only?: string; label?: string }) {
  const { items, setItems, save } = useOrder(cardsOf(n, long), refuses ? BUSY : undefined);
  const { notify, notice, open } = useNotice();
  const { ask, question } = useBlockedQuestion();
  const onMove = async (m: Move<string>) => {
    await save((all) => put(all, m.id, m.to));
    if (m.answer) setItems((all) => all.map((c) => (c.id === m.id ? { ...c, lines: [{ icon: CircleAlert, text: m.answer!, warn: true }] } : c)));
  };
  return (
    <div className="w-full min-w-0">
      <Board<string>
        label={label}
        columns={WORK}
        cards={items}
        startAt="todo"
        onOpen={(id) => open(items.find((c) => c.id === id)!.title)}
        onMove={readOnly ? undefined : onMove}
        ask={(_, to) => (to.in === "blocked" ? ask() : undefined)}
        visible={only ? (c) => c.title.includes(only) : undefined}
        notify={notify}
      />
      {question}
      {notice}
    </div>
  );
}

function Stages() {
  const start = ["plan", "idea", "open", "none", "idea", "appr", "plan"].map((column, i): BoardCard => ({ id: `v${i}`, in: column, title: TITLES[i]!, foot: ["Asset", "Table", "Site", "Work item"][i % 4] }));
  const { items, onMove } = useOrder(start);
  const { notify, notice, open } = useNotice();
  return <div className="w-full min-w-0"><Board label="Store openings, by stage" columns={STAGES} cards={items} startAt="plan" onOpen={(id) => open(items.find((c) => c.id === id)!.title)} onMove={onMove} notify={notify} />{notice}</div>;
}

const page = (id: string, title: string, where = "", description?: string): TreeNode => ({ id, title, in: where, description });
const PAGES: TreeNode[] = [
  page("p0", "About this project"), page("p1", "How we count"), page("p2", "What is a sale", "p1"), page("p3", "Returns", "p1"),
  page("p4", "Gift cards", "p1", "What counts when a card is sold, and when it is used"), page("p5", "Rules for each country", "p3"), page("p6", "Germany", "p5"),
  page("p7", "Without a receipt", "p6"), page("p8", "Paid with a gift card", "p7"), page("p9", "The card is lost", "p8"), page("p10", "Bought before 2024", "p9"),
  page("p11", "Stores"), page("p12", "Harbor Street", "p11"), page("p13", "Old Mill", "p11", "Opened in 2019, near the station"), page("p14", "Questions people ask"),
];
const LONG_PAGES = PAGES.map((x) => (x.id === "p2" ? { ...x, title: LONG_NAME } : x.id === "p10" ? { ...x, title: LONG_WORD } : x));
const MANY_PAGES = [...PAGES, ...Array.from({ length: 200 }, (_, i) => page(`m${i}`, `Store ${String(i + 1).padStart(3, "0")}`, i % 4 ? `m${i - (i % 4)}` : "p11"))];

const OWN: Partial<TreeProps> = {
  bare: true,
  first: { id: "p0", reason: "“About this project” always stands first." },
  more: () => ({ destructive: [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => {} }] }),
};

function Pages({ start, at = "p3", refuses, readOnly, own, label = "Pages" }: { start: TreeNode[]; at?: string; refuses?: boolean; readOnly?: boolean; /** In a card of a page, with a first one that stays and an action of the page. */ own?: boolean; label?: string }) {
  const { items, onMove } = useOrder(start, refuses ? "Jordan Lee changed the order a moment ago." : undefined);
  const { notify, notice } = useNotice();
  const [current, setCurrent] = useState(at);
  return (
    <div className="w-full max-w-80">
      <Tree label={label} nodes={items} current={current} onOpen={setCurrent} onMove={readOnly ? undefined : onMove} onAdd={readOnly ? undefined : (where) => notify(where ? `This would add a page under “${items.find((x) => x.id === where)!.title}”.` : "This would ask for the name of the new page.")} notify={notify} {...(own && OWN)} />
      {notice}
    </div>
  );
}

const SECTIONS: SectionInfo[] = [
  { id: "s1", title: "Start here", description: "Read these first." }, { id: "s2", title: "Numbers every week" },
  { id: "s3", title: "When a store opens", description: "Steps in order." }, { id: "s4", title: "Old reports" },
];
const THINGS: [string, string, string, SectionItem["icon"]][] = [
  ["s1", "How we count a sale", "Knowledge page", BookOpen], ["s2", "Weekly sales by store", "Asset", LayoutGrid], ["s2", "Store numbers", "Site", Globe],
  ["s2", "receipts_daily", "Table", Table], ["s2", "Nightly store report", "Automation", Zap], ["s3", "Opening a store, step by step", "Knowledge page", BookOpen],
  ["s3", "Write the opening notice", "Prompt", MessageSquareText], ["s3", LONG_NAME, "Resource", FileText],
];

function Collection({ refuses, readOnly }: { refuses?: boolean; readOnly?: boolean }) {
  const { items, setItems, save, onMove } = useOrder<SectionItem>(THINGS.map(([where, title, kind, icon], i) => ({ id: `i${i}`, in: where, title, kind, icon })), refuses ? "Jordan Lee changed the collection a moment ago, so look at it first." : undefined);
  const [sections, setSections] = useState(SECTIONS);
  const { notify, notice, open } = useNotice();
  return (
    <div className="w-full min-w-0">
      <Sections
        sections={sections}
        items={items}
        onOpen={(id) => open(items.find((x) => x.id === id)!.title)}
        notify={notify}
        changes={readOnly ? undefined : {
          onMove,
          onMoveSection: async (m) => {
            await wait();
            setSections((all) => put(all.map((s) => ({ ...s, in: "" })), m.id, m.to));
          },
          onAdd: () => notify("This would open the list of items you can add."),
          onTakeOut: async (id) => {
            const before = items;
            await save((all) => all.filter((x) => x.id !== id));
            return () => setItems(before);
          },
          onSaveSection: async (text, id) => {
            await wait();
            setSections((all) => (id ? all.map((s) => (s.id === id ? { ...s, ...text } : s)) : [...all, { id: `n${all.length}`, ...text }]));
          },
          onRemoveSection: async (id) => {
            await wait();
            setSections((all) => all.filter((s) => s.id !== id));
            return () => { setSections(sections); setItems(items); };
          },
        }}
      />
      {notice}
    </div>
  );
}

export const boardsAndTrees: GalleryEntry = {
  id: "boards-and-trees",
  title: "Boards, trees and sections",
  covers: ["board", "board-parts", "board-sections", "board-section-edit", "tree", "tree-level", "tree-move"],
  use: "A board when the column is the question: how far is it? Up to about seven columns. A tree when things stand under other things, and people know roughly where to look. Sections when someone decides the order in which others read.",
  avoid: "For everything else use a list, and always when there are more than about 200.",
  specimens: [
    { name: "A board", show: () => <Work /> },
    { name: "A move that is refused", show: () => <Work n={5} refuses label="Refusing work" /> },
    { name: "A column that nobody can move into", show: () => <Stages /> },
    { name: "A board with long names", show: () => <Work long label="Long work" /> },
    { name: "Cards with actions of the page, and a remark", show: () => <OwnActions /> },
    { name: "200 cards", show: () => <Work n={200} label="Much work" /> },
    { name: "One card", show: () => <Work n={1} label="One item" /> },
    { name: "A filter, for someone who can only read", show: () => <Work readOnly only="store" label="Filtered work" /> },
    { name: "Pages", show: () => <Pages start={PAGES} /> },
    { name: "8 levels, with long names", show: () => <Pages start={LONG_PAGES} at="p10" label="Deep pages" /> },
    { name: "A page that is not moved", show: () => <Pages start={PAGES} refuses label="Refusing pages" /> },
    { name: "Pages in a card, the first one stays", show: () => <Pages start={PAGES} own label="Pages of a project" /> },
    { name: "215 pages, read only", show: () => <Pages start={MANY_PAGES} at="p12" readOnly label="Many pages" /> },
    { name: "No pages", show: () => <Pages start={[]} label="Empty pages" /> },
    { name: "Sections", show: () => <Collection /> },
    { name: "Sections that refuse", show: () => <Collection refuses /> },
    { name: "Sections to read", show: () => <Collection readOnly /> },
    { name: "Loading", show: () => <div className="w-full rounded-lg border bg-card p-3.5"><LoadingRows rows={5} /></div> },
    { name: "Did not load", show: () => <div className="w-full rounded-lg border bg-card p-3.5"><NotLoaded small what="This board" still="Nothing has changed." onRetry={() => {}} /></div> },
  ],
};
