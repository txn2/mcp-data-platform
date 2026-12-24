import * as React from "react";

import { Button } from "@/components/ui/button";
import { CodeBlock, CopyLine, type CodeHandle } from "@/components/ui/code";
import { CompareCode, CompareValues, type ValueChange } from "@/components/ui/compare";
import { JsonBlock } from "@/components/ui/json";
import { LoadingRows, Loading, NotLoaded } from "@/components/ui/say";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

// Playwright reads this file outside a browser, where the guard for unsaved
// changes that this part uses cannot load.
const WrittenText = React.lazy(() => import("@/components/ui/document").then((m) => ({ default: m.WrittenText })));

const rep = <T,>(n: number, make: (i: number) => T) => Array.from({ length: n }, (_, i) => make(i));

const SOURCE = `# Adds up sales for every store after closing.
import warehouse, files

STORES = 41

def load(day):
    rows = warehouse.ask("select store_id, total from receipts_daily where day = ?", day)
    if not rows:
        raise ValueError("receipts_daily was not loaded yet")
    return rows

def add(rows):
    out = {}
    for r in rows:
        out[r["store_id"]] = out.get(r["store_id"], 0) + r["total"]
    return out

def main(day):
    totals = add(load(day))
    missing = STORES - len(totals)
    if missing:
        print("Missing stores:", missing)
    files.save("weekly.csv", totals)
    return {"stores": len(totals), "missing": missing}`;

const PRINTED = "16:08:55  Started\n16:08:56  Asking the warehouse for December 21\n16:09:26  No answer, trying again\n16:10:02  receipts_daily has no rows for this day\n16:10:02  Stopped";
const MANY = rep(10_000, (i) => `Store ${String((i % 41) + 1).padStart(3, "0")}: ${(i * 37) % 9000} sales${i === 7341 ? ", no till number" : ""}`).join("\n");

const EVENT = {
  tool: "Ask the warehouse",
  session: "ses_01jf8q2m7x4k",
  arguments: { connection: "warehouse", question: "Sales by store last week", limit: 50, api_key: "[REDACTED]", filters: { region: "north", open: true, districts: ["harbor", "old town"] }, comment: "" },
  result: { rows: 41, took_ms: 842, error: null, warnings: [] },
};
const ANSWER = { day: "2026-12-21", stores: rep(1240, (i) => ({ id: i + 1, name: `Store ${i + 1}`, sales: (i * 37) % 9000, open: i % 7 > 0 })) };

const QUERY = `-- Sales of each store for the last week
select
  s.name,
  s.district,
  sum(r.total) as sales,
  count(distinct r.receipt_id) as receipts
from warehouse.sales.receipts_daily r
join warehouse.sales.stores s on s.id = r.store_id
where r.day >= current_date - interval '7' day
  and s.closed_on is null
  and r.channel = 'store'
group by s.name, s.district
order by sales desc
limit 50`;
const QUERY_AFTER = QUERY.replace("sum(r.total)", "sum(r.total - r.returned)").replace("\n  and r.channel = 'store'", "").replace("limit 50", "limit 100\noffset 0");
const COLUMNS = rep(400, (i) => (i % 90 === 40 ? `  sum(case when store_id = ${i} then total end) as store_${i},` : `  max(column_${i}) as column_${i},`)).join("\n");

const BEFORE = "One row for each line on a receipt, from every open store. Returns are negative. Loaded every night at 2 AM.";
const AFTER = "One row for each line on a receipt, from every open store and the web shop. Returns are negative. Loaded every hour.";
const CHANGES: ValueChange[] = [
  { name: "Description", before: BEFORE, after: AFTER },
  { name: "Owner", before: "Jordan Lee", after: "Priya Shah" },
  { name: "Region", before: "", after: "North" },
  { name: "Tags", before: "sales, weekly", after: "sales" },
  { name: "Full name", before: "warehouse.sales.receipts_daily", after: "warehouse.sales.receipts_daily" },
  { name: "Keep for", before: "90 days", after: "2 years" },
];

const TEXT = `One row for each line on a receipt, from **every open store**. Returns are negative.

- Loaded every night at 2 AM
- Closed stores stay in it

## Not included

The web shop has its own table. Gift cards are counted when they are used, not when they are sold.

## Who uses it

The weekly report and the district managers. Ask the sales team before you change what a row means. Rows that arrive late are added to the day they belong to, so yesterday can still grow until noon.`;

const column = "grid w-full grid-cols-[minmax(0,1fr)] gap-3.5";
const wait = () => new Promise<void>((done) => setTimeout(done, 700));

function Run() {
  const source = React.useRef<CodeHandle>(null);
  return (
    <div className={column}>
      <p>Failed: receipts_daily was not loaded yet. <Button type="button" variant="link" onClick={() => source.current?.goToLine(9)}>Go to line 9</Button></p>
      <CodeBlock title="What it printed" text={PRINTED} />
      <JsonBlock title="What it gave back" value={{ day: "2026-12-21", stores: 41, missing: 2, totals: { harbor_street: 48210.5, old_mill: 39044 }, notes: "Two stores sent nothing.", files: ["weekly.csv", "weekly.pdf"], next: null }} />
      <CodeBlock ref={source} title="Source" language="Python" text={SOURCE} mistake={{ line: 9, text: "“receipts_daily was not loaded yet”. The automation stopped here." }} />
    </div>
  );
}

function Description({ start, fails = false }: { start: string; fails?: boolean }) {
  const [text, setText] = React.useState(start);
  const save = async (next: string) => {
    await wait();
    if (fails) throw new Error("dropped");
    setText(next);
  };
  return <WrittenText title="Description" about="Changed Dec 9 by Jordan Lee" text={text} none="Nobody has described this table yet. Say what one row is, and what is left out." onSave={save} />;
}

function Clash() {
  const [text, setText] = React.useState(BEFORE);
  const [clashed, setClashed] = React.useState(false);
  return (
    <WrittenText
      title="Description"
      about="Changed Dec 9 by Jordan Lee"
      text={text}
      none="Nobody has described this table yet."
      onSave={async () => { await wait(); setClashed(true); throw new Error("changed meanwhile"); }}
      newer={clashed ? { title: "Jordan Lee saved another text a minute ago", text: AFTER, useLabel: "Use Jordan’s value", onUse: () => setText(AFTER), onKeep: async (mine) => { await wait(); setText(mine); } } : undefined}
    />
  );
}

export const documents: GalleryEntry = {
  id: "documents",
  title: "Code, documents and comparisons",
  covers: ["code", "json", "compare", "document", "document-parts"],
  use: "To read code, an answer, a changed value or a description inside a page. A long one starts with its first lines, says how much there is, and opens in full. A mistake has a link to its line.",
  avoid: "Not for writing code, which has the code editor, or a whole page of text, which has the Markdown editor. The versions of a file have version history. For settings, use fields.",
  specimens: [
    { name: "A run", show: () => <Run /> },
    { name: "An event", show: () => <JsonBlock title="Request and response" value={EVENT} /> },
    { name: "What changes", show: () => <CompareValues title="What changes" values={CHANGES} /> },
    { name: "Changed code", show: () => <CompareCode title="The query" before={QUERY} after={QUERY_AFTER} /> },
    { name: "A description", show: () => <Description start={TEXT} /> },
    {
      name: "To copy",
      show: () => (
        <div className={column}>
          <CopyLine title="Address" text="https://portal.example.com/hooks/till-receipts" />
          <CopyLine title="Show the form on another website" help="Paste this where the form should appear." text={'<iframe src="https://portal.example.com/f/store-feedback" title="Store feedback" width="100%" height="480"></iframe>'} />
          <CopyLine title="Ask this table for its newest rows" text={"select store_id, sold_at, total\nfrom warehouse.sales.receipts_daily\nwhere sold_at > current_date - interval '1' day  -- since yesterday\nlimit 50"} />
          <CopyLine title="The longest address" text={`https://portal.example.com/hooks/${LONG_WORD}`} />
        </div>
      ),
    },
    {
      name: "Nothing",
      show: () => (
        <div className={column}>
          <CodeBlock title="What it printed" text="" none="It printed nothing." />
          <JsonBlock title="What it gave back" none="It gave nothing back." />
          <JsonBlock title="An answer with nothing in it" value={{}} />
          <CompareCode title="The query" before={QUERY} after={QUERY} />
          <CompareValues title="Owner" values={[{ name: "Owner", before: "Jordan Lee", after: "Jordan Lee" }]} />
          <WrittenText title="Description" text="" none="Nobody has described this table yet." />
          <Description start="" />
        </div>
      ),
    },
    {
      name: "One",
      show: () => (
        <div className={column}>
          <CodeBlock title="What it printed" text="ok" />
          <JsonBlock title="What it gave back" value={true} />
          <CompareCode title="The query" before="select 1" after="select 2" />
          <CompareValues title="Owner" values={[{ name: "Owner", before: "Jordan Lee", after: "Priya Shah" }]} />
        </div>
      ),
    },
    {
      name: "Many",
      show: () => (
        <div className={column}>
          <CodeBlock title="All it printed" text={MANY} />
          <JsonBlock title="All stores" value={ANSWER} />
          <CompareCode title="A long query" before={COLUMNS} after={COLUMNS.replace(/ then total end/g, " then total - returned end")} />
          <CompareValues title="Forty changes" values={rep(40, (i) => ({ name: `Column extra_${i + 1}`, before: "", after: "Added by the last load" }))} />
        </div>
      ),
    },
    {
      name: "The longest",
      show: () => (
        <div className={column}>
          <CodeBlock title={LONG_NAME} text={`16:08:55  Started\n16:08:56  ${rep(90, (i) => `store-${i + 1}=${(i * 91) % 700}`).join(" ")}\n16:08:57  ${LONG_WORD}`} />
          <JsonBlock title="A long answer" value={{ [LONG_WORD]: LONG_NAME, notes: rep(12, () => "The manager wrote that the second till was closed for an hour.").join(" ") }} />
          <CompareValues title="Long values" values={[{ name: LONG_WORD, before: rep(6, () => BEFORE).join(" "), after: `${rep(5, () => BEFORE).join(" ")} ${AFTER}` }, { name: "Owner", before: LONG_NAME, after: "Priya Shah" }]} />
        </div>
      ),
    },
    {
      name: "Not as expected",
      show: () => (
        <div className={column}>
          <JsonBlock title="An answer that was cut off" raw={'{"tool": "Ask the warehouse", "arguments": {"question": "Sales by sto'} />
          <CompareValues title="Two large files" values={[]} tooLarge={{ text: "These files are too large to compare here: 212 MB and 214 MB.", onDownload: () => {} }} />
          <NotLoaded what="The request" onRetry={() => {}} />
          <Loading><LoadingRows rows={3} /></Loading>
        </div>
      ),
    },
    { name: "Saving fails", show: () => <Description start={BEFORE} fails /> },
    { name: "Someone else saved first", show: () => <Clash /> },
  ],
};
