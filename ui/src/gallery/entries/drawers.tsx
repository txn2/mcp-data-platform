import { useState } from "react";
import { Database, LayoutGrid, Play, Plug, Wrench } from "lucide-react";

import { ArgumentsNotKept } from "@/components/ArgumentsNotKept";
import { BottomSheet } from "@/components/patterns/BottomSheet";
import { DrawerShell } from "@/components/patterns/DrawerShell";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { RecordDrawer, type RecordShown } from "@/components/ui/detail-record";
import { Status } from "@/components/ui/status";
import { TextAreaField } from "@/components/ui/text-field";
import { CopyId, Fact, Gap, Who } from "@/components/ui/values";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const SQL = "SELECT store_id, sum(net_sales) AS sales, sum(returns) AS returns\nFROM sales.weekly.store_totals\nWHERE week_start = DATE '2026-12-14'\nGROUP BY store_id\nORDER BY sales DESC\nLIMIT 100";
const NO_COLUMN = "Table 'sales.weekly.store_totals' does not have a column named 'returns'.";
const TRACE = [NO_COLUMN, ...Array.from({ length: 199 }, (_, i) => `    at step ${i + 1}: planner.resolve(store_totals.returns) line ${212 + i * 3}`)].join("\n");

const about = (purpose?: string) => (
  <>
    <Fact label="Who"><Who name="Priya Shah" email="priya@example.com" /></Fact>
    {purpose && <Fact label="Purpose">{purpose}</Fact>}
    <Fact label="Tool">Run a query <span className="font-mono text-code text-muted-foreground">trino_query</span></Fact>
    <Fact label="Session"><Gap kind="none">Not part of a session</Gap></Fact>
  </>
);
const technical = (
  <>
    <Fact label="Record"><CopyId id="evt_01hv9m2k7q0000c1a4" what="the record’s identifier" /></Fact>
    <Fact label="Persona">Analyst</Fact>
    <Fact label="Size sent">312 characters</Fact>
  </>
);
const again = <Button type="button"><Play />Run again in “Try It”</Button>;
const base = { about: about("Weekly sales report for the Monday call"), technical, connection: "Warehouse" };

const RECORDS: RecordShown[] = [
  { ...base, id: "1", icon: Database, title: "Run a query, Warehouse", word: "Failed", when: "Dec 22, 4:07 PM · took 412 ms", reason: { title: "Why it failed", text: NO_COLUMN }, actions: again, sent: { connection: "Warehouse", sql: SQL, limit: 100 } },
  { ...base, id: "2", icon: LayoutGrid, title: "Save an asset", word: "Done", when: "Dec 22, 3:58 PM · took 1.2 s", connection: undefined, sent: { name: "Weekly sales by store", content_type: "text/html" } },
  { ...base, id: "3", icon: Plug, title: "Call an API, Weather service", word: "Refused", when: "Dec 22, 3:41 PM · took 8 ms", reason: { title: "Why it was not allowed", text: "Priya Shah may read from the Weather service but not change anything in it. You can allow it under People.", refused: true }, sent: { method: "POST", path: "/v1/alerts", body: { city: "Springfield", message: "Store closed" } } },
  { ...base, id: "4", icon: Plug, title: "Call an API, Weather service", word: "Waiting for approval", when: "Dec 22, 3:40 PM", hold: <><b>It has not run yet.</b> Someone has to approve it first, and nothing has been changed.</>, sent: { method: "DELETE", path: "/v1/alerts/118" } },
  { ...base, id: "5", icon: Database, title: "Run a query, Warehouse", word: "Failed", when: "Dec 22, 3:30 PM · took 2 min 4 s", reason: { title: "Why it failed", text: TRACE }, sent: { rows: Array.from({ length: 1250 }, (_, i) => ({ store: 101 + i, sales: i * 91 })) } },
  { ...base, id: "6", icon: Wrench, title: "List connections", word: "Done", when: "Dec 22, 3:12 PM · took 40 ms", connection: undefined, sent: {} },
  { ...base, id: "7", icon: Plug, title: "Call an API, Payroll", word: "Done", when: "Dec 22, 3:10 PM · took 212 ms", notKept: <ArgumentsNotKept connection="Payroll" />, sent: undefined },
  { ...base, id: "8", icon: Database, title: `${LONG_NAME}, ${LONG_WORD}`, word: "Done", when: "Dec 21, 9:02 AM · took 9 s", about: about(LONG_NAME), sent: { [LONG_WORD]: LONG_WORD, q: "Q" } },
];

function Activity() {
  const [at, setAt] = useState<number | null>(null);
  return (
    <ul className="grid w-full" aria-label="All activity">
      {RECORDS.map((r, i) => (
        <li key={r.id} className="border-b last:border-b-0">
          <button type="button" aria-current={i === at || undefined} className="grid min-h-11 w-full cursor-pointer gap-0.5 py-2 text-left hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring" onClick={() => setAt(i)}>
            <span className="wrap-anywhere">{r.title}</span>
            <Status word={r.word} className="text-xs" />
          </button>
        </li>
      ))}
      {at !== null && <RecordDrawer record={RECORDS[at]!} steps={{ at, total: RECORDS.length, onStep: (by) => setAt(at + by) }} onClose={() => setAt(null)} />}
    </ul>
  );
}

function OnItsWay({ load }: { load: "loading" | "failed" }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>{load === "loading" ? "Still loading" : "Did not load"}</Button>
      {open && <RecordDrawer record={RECORDS[0]!} load={load} onRetry={() => setOpen(false)} onClose={() => setOpen(false)} />}
    </>
  );
}

function Review() {
  const [open, setOpen] = useState(false);
  const [note, setNote] = useState("");
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>Something to fill in</Button>
      {open && (
        <DrawerShell title="Returns are counted twice" onClose={() => setOpen(false)} footer={<div className="flex justify-end gap-2"><Button variant="outline" onClick={() => setOpen(false)}>Decline</Button><Button onClick={() => setOpen(false)}>Approve</Button></div>}>
          <p>Priya Shah noticed it on December 20, while checking the Monday report.</p>
          <TextAreaField label="Note" value={note} onChange={setNote} />
        </DrawerShell>
      )}
    </>
  );
}

function FromBelow() {
  const [open, setOpen] = useState(false);
  const [mine, setMine] = useState(true);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>Filters</Button>
      <BottomSheet open={open} onOpenChange={setOpen} title="Filters" footer={<><Button variant="outline" onClick={() => setMine(false)}>Clear all</Button><Button onClick={() => setOpen(false)}>Show 6 assets</Button></>}>
        <CheckField label="Only mine" value={mine} onChange={setMine} />
      </BottomSheet>
    </>
  );
}

export const drawers: GalleryEntry = {
  id: "drawers",
  title: "Detail drawers",
  covers: ["detail-record"],
  use: "For the whole of one row without leaving the list. Previous and Next go through the list, and closing goes back to the row.",
  avoid: "What people link to or work on for longer is a page. Changing a few values is a sheet.",
  specimens: [
    { name: "From a list: every ending, the longest names, nothing sent, not recorded", show: () => <Activity /> },
    { name: "On its way, and not loaded", show: () => <><OnItsWay load="loading" /><OnItsWay load="failed" /></> },
    { name: "Something to fill in: a press behind does nothing", show: () => <Review /> },
    { name: "Choices from the bottom of a phone", show: () => <FromBelow /> },
  ],
};
