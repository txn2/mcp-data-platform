import * as React from "react";

import { LONG_WORD, type GalleryEntry } from "../types";

// Loaded when it is drawn: the editor needs a browser, and Playwright reads
// this file outside one.
const CodeFile = React.lazy(() => import("@/components/ui/code-file").then((m) => ({ default: m.CodeFile })));
const SourceEditor = React.lazy(() => import("@/components/SourceEditor").then((m) => ({ default: m.SourceEditor })));

const PYTHON = `import json
from datetime import date, timedelta

STORES_OPEN = 214

def last_full_week(today):
    start = today - timedelta(days=today.weekday() + 7)
    return start, start + timedelta(days=6)

def totals(rows):
    result = {}
    for row in rows:
        store = row['store_id']
        result[store] = result.get(store, 0) + row['net_sales']
    return result

def run(platform):
    start, end = last_full_week(date.today())
    rows = platform.query('warehouse', 'weekly_store_sales', start=start)
    platform.save_asset('Weekly sales by store', json.dumps(totals(rows)))`;
const JSON_TEXT = '{\n  "report": "Weekly sales by store",\n  "stores": 214,\n  "closed": [118, 142],\n  "columns": ["Store", "Sales", "Returns"]\n}';
const JSON_BAD = '{\n  "report": "Weekly sales by store",\n  "stores": 214\n  "closed": [118, 142]\n}';
const CSS_TEXT = ":root {\n  --accent: #0e7490;\n}\n\n/* The page */\nbody {\n  margin: 0;\n  font: 16px/1.5 sans-serif;\n}";
const YAML_TEXT = "stores:\n  - id: 101\n    name: Springfield\n    open: true\n  - id: 102\n    name: Riverside\n    open: false";
const ROWS = Array.from({ length: 20_000 }, (_, i) => `row_${i} = ${i * 7}`).join("\n");

const BROKEN = "The automation will fail the next time it runs.";
const HIGH = "h-120 rounded-md border overflow-hidden";
const wait = () => new Promise<void>((done) => setTimeout(done, 600));
const none = () => {};

function Whole({ name = "weekly_report.py", contentType = "text/x-python", start = PYTHON, fails = false, clash = false }: { name?: string; contentType?: string; start?: string; fails?: boolean; clash?: boolean }) {
  const [text, setText] = React.useState(start);
  const [failing, setFailing] = React.useState(fails);
  const [newer, setNewer] = React.useState(false);
  const save = async (next: string) => {
    await wait();
    setFailing(false);
    if (clash) setNewer(true);
    if (failing || clash) throw new Error("not saved");
    setText(next);
  };
  return (
    <CodeFile
      className={HIGH}
      name={name}
      contentType={contentType}
      text={text}
      onBack={none}
      onSave={save}
      onComment={wait}
      whenBroken={BROKEN}
      newer={newer ? {
        title: "Lena Fischer saved a newer version 4 minutes ago.",
        kept: "The version by Lena Fischer stays in the list of versions.",
        onCompare: none,
        onKeep: async (mine) => { await wait(); setText(mine); setNewer(false); },
        onUse: () => { setText(`${start}\n# from Lena`); setNewer(false); },
      } : undefined}
    />
  );
}

function Part({ start, contentType, fileName }: { start: string; contentType: string; fileName?: string }) {
  const [text, setText] = React.useState(start);
  return <div className="w-full min-w-0"><SourceEditor content={text} contentType={contentType} fileName={fileName} onChange={setText} /></div>;
}

const closed = { name: "weekly_report.py", contentType: "text/x-python", text: "", onBack: none, whenBroken: BROKEN, className: "min-h-0 rounded-md border" };

export const codeEditor: GalleryEntry = {
  id: "code-editor",
  title: "Code editor",
  covers: ["code-file", "code-bar"],
  use: "To read a whole file and change it. It opens for reading; Edit is a step of its own. A mistake is named with its line. Name, state, Save and Discard are in the same place for every kind of file.",
  avoid: "Not for a few lines inside a page, which have a block of code, or for text people read, which has the Markdown editor.",
  specimens: [
    { name: "A file", show: () => <Whole /> },
    { name: "A mistake", show: () => <Part start={JSON_BAD} contentType="application/json" fileName="weekly-sales.json" /> },
    { name: "Style sheet", show: () => <Part start={CSS_TEXT} contentType="text/plain" fileName="styles.css" /> },
    { name: "Settings", show: () => <Part start={YAML_TEXT} contentType="application/yaml" fileName="store-list.yaml" /> },
    { name: "Saving fails", show: () => <Whole name="weekly-sales.json" contentType="application/json" start={JSON_TEXT} fails /> },
    { name: "Someone else saved first", show: () => <Whole clash /> },
    { name: "To read only", show: () => <CodeFile className={HIGH} name="weekly_report.py" contentType="text/x-python" text={PYTHON} onBack={none} whenBroken={BROKEN} /> },
    { name: "The longest", show: () => <Whole name={`${LONG_WORD}.py`} start={`${PYTHON}\n# ${"x".repeat(6000)}`} /> },
    { name: "20,000 lines", show: () => <Whole name="rows.py" start={ROWS} /> },
    { name: "Empty", show: () => <Whole name="new.py" start="" /> },
    { name: "Opening", show: () => <CodeFile {...closed} state="loading" /> },
    { name: "Could not be opened", show: () => <CodeFile {...closed} state="failed" onRetry={none} /> },
    { name: "Too large", show: () => <CodeFile {...closed} state={{ tooLarge: 14 * 1024 * 1024 }} onDownload={none} /> },
  ],
};
