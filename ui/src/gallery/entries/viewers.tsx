import { useEffect, useState, type ReactNode } from "react";

import { AssetPreviewModal } from "@/components/AssetPreviewModal";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { HtmlRenderer } from "@/components/renderers/HtmlRenderer";
import { Button } from "@/components/ui/button";
import { ExpandedView } from "@/components/ui/expanded-view";
import { FileNotLoaded, NoPreview, TooLargeToShow, ViewerFrame, ViewerIn } from "@/components/ui/viewer";
import { FILES, SALES_CSV } from "../viewerServer";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const KB = 1024;
const MB = KB * KB;

let served: Promise<unknown> | undefined;
const serve = () => (served ??= Promise.all([import("@/mocks/browser"), import("../viewerServer")]).then(([{ worker }, { viewerHandlers }]) => worker.use(...viewerHandlers)));

/** Waits for the gallery's own answers, for what is read by its address. */
function Served({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false);
  useEffect(() => { void serve().then(() => setReady(true)); }, []);
  return ready ? <div className="w-full min-w-0">{children}</div> : null;
}

/** The same content in its place, or over the whole window. */
function Whole() {
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="grid w-full min-w-0 justify-items-start gap-2">
      <Button type="button" variant="outline" onClick={() => setExpanded(true)}>Expand the table</Button>
      <ExpandedView expanded={expanded} title={LONG_NAME} onClose={() => setExpanded(false)}>
        <div className="w-full min-w-0"><ContentRenderer contentType="text/csv" fileName="weekly-sales.csv" content={SALES_CSV} /></div>
      </ExpandedView>
    </div>
  );
}

const byAddress = (path: string, contentType: string, sizeBytes: number) => () => <Served><ContentRenderer contentType={contentType} contentUrl={`${FILES}/${path}`} fileName={path} sizeBytes={sizeBytes} /></Served>;
const byText = (contentType: string, fileName: string, content: string) => () => <div className="w-full min-w-0"><ContentRenderer contentType={contentType} fileName={fileName} content={content} /></div>;

const UNEVEN = "Weekly sales by store\n\"Week of December 14, 2026\"\nStore,District,Sales\nStore 101,North,41200\nStore 102,South\nStore 103,East,43154,counted twice\nStore 104,West,44131";
const RECORDS = ['{"store":"Store 101","sales":41200,"open":true}', "not a record", '{"store":"Store 102","sales":42177,"open":false}', '{"store":"Store 103","sales":43154,"tags":["late","north"]}'].join("\n");
const EVENTS = ['{"event":"opened","store":101}', '{"kind":"count","at":"2026-12-14","found":{"shelf":4}}', '{"error":"scanner off line"}'].join("\n");
const JSON_FILE = JSON.stringify({
  report: "Weekly sales by store",
  week: { start: "2026-12-14", end: "2026-12-20" },
  stores: [{ id: 101, name: "Springfield", open: true, sales: 41200 }, { id: 118, name: "Riverside", open: false, sales: 57809, note: null }],
  columns: ["Store", "Sales", "Returns"],
});
const SQL = "-- Weekly sales, one row for each store\nSELECT store_id,\n       sum(net_sales) AS sales,\n       sum(returns) AS returns\nFROM sales.weekly.store_totals\nWHERE week_start = DATE '2026-12-14'\nGROUP BY store_id\nORDER BY sales DESC";
const DRAWING = '<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="800" viewBox="0 0 1200 800"><path fill="#cfe5ee" d="M0 0h1200v800H0z"/><circle cx="900" cy="200" r="90" fill="#f4c95d"/><path fill="#40808c" d="m0 800 330-500 210 250 280-370 380 620z"/></svg>';
const PICTURE = `data:image/svg+xml,${encodeURIComponent(DRAWING)}`;
const LOGO = '<svg xmlns="http://www.w3.org/2000/svg" width="420" height="140"><circle cx="70" cy="70" r="52" fill="#0b7285"/><text x="145" y="84" font-size="42" fill="#0b7285" font-family="sans-serif">Harbor</text></svg>';
const GRAPH = `digraph { rankdir=LR; node [shape=box, style=rounded]; ${["Till", "Store total", "Weekly table", "Check", "Report", "Email", "Store managers", "Regional leads"].map((n, i, all) => (i ? `"${all[i - 1]}" -> "${n}";` : "")).join(" ")} }`;
const CHART = JSON.stringify({ title: "Sales last week, in thousands", width: 480, height: 220, data: { values: ["North", "South", "East", "West"].map((d, i) => ({ District: d, Sales: 40 + i * 9 })) }, mark: "bar", encoding: { x: { field: "District", type: "nominal", axis: { labelAngle: 0 } }, y: { field: "Sales", type: "quantitative" } } });
const LOST_CHART = JSON.stringify({ data: { url: "https://example.com/sales.csv" }, mark: "bar" });
const MOTION = JSON.stringify({ v: "5.7.0", fr: 30, ip: 0, op: 60, w: 320, h: 180, layers: [{ ty: 4, ip: 0, op: 60, st: 0, ks: { o: { k: 100 }, r: { k: 0 }, p: { a: 1, k: [{ t: 0, s: [60, 90, 0], i: { x: [0.5], y: [1] }, o: { x: [0.5], y: [0] } }, { t: 60, s: [260, 90, 0] }] }, a: { k: [0, 0, 0] }, s: { k: [100, 100, 100] } }, shapes: [{ ty: "gr", it: [{ ty: "el", p: { k: [0, 0] }, s: { k: [50, 50] } }, { ty: "fl", c: { k: [0.04, 0.45, 0.52, 1] }, o: { k: 100 } }, { ty: "tr", p: { k: [0, 0] }, a: { k: [0, 0] }, s: { k: [100, 100] }, r: { k: 0 }, o: { k: 100 } }] }] }] });
const PAGE = "#### Weekly sales by store\n\nSales rose in **eleven** stores.\n\n| Store | Sales |\n|---|---|\n| Springfield | 41,200 |\n| Riverside | 57,809 |\n\n```mermaid\nflowchart LR\n  A[Till] -->\n```\n";
const DECK = '<!doctype html><html lang="en"><head><title>Weekly sales</title><script src="/portal/vendor/reveal/reveal.js"></script></head><body style="margin:0;font-family:sans-serif"><div class="reveal"><div class="slides"><section><h4 style="font-size:2em">Weekly sales by store</h4></section></div></div></body></html>';

function Preview({ id, name, size, label }: { id: string; name: string; size: number; label: string }) {
  const [open, setOpen] = useState(false);
  return (
    <Served>
      <Button variant="outline" onClick={() => setOpen(true)}>{label}</Button>
      {open && <AssetPreviewModal assetId={id} assetName={name} contentType="text/csv" sizeBytes={size} onClose={() => setOpen(false)} />}
    </Served>
  );
}

const Framed = ({ name, children }: { name: string; children: ReactNode }) => (
  <div className="w-full min-w-0"><ViewerIn file={{ url: PICTURE, name }}><ViewerFrame name={name}>{children}</ViewerFrame></ViewerIn></div>
);

export const viewers: GalleryEntry = {
  id: "viewers",
  title: "Viewers",
  covers: ["viewer", "viewer-find", "viewer-play", "viewer-tabs", "viewer-zoom", "expanded-view"],
  use: "Wherever a file is read: its own page, a preview, a version, a shared page. Give the file to ContentRenderer, which picks the viewer.",
  avoid: "A viewer made for one page, or a file's text shown with no tools around it.",
  specimens: [
    { name: "Table (CSV)", show: byText("text/csv", "weekly-sales.csv", SALES_CSV) },
    { name: "Titles and uneven rows", show: byText("text/csv", "uneven.csv", UNEVEN) },
    { name: "Long names and values", show: byText("text/csv", `${LONG_NAME}.csv`, `${LONG_NAME},${LONG_WORD}\n${LONG_NAME.repeat(5)},${LONG_WORD.repeat(3)}\nshort,1`) },
    { name: "Workbook", show: byAddress("sales.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", 84 * KB) },
    { name: "Workbook that cannot be read", show: byAddress("damaged.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", 84 * KB) },
    { name: "Data file (Parquet)", show: byAddress("sales.parquet", "application/vnd.apache.parquet", 3530) },
    { name: "Records", show: byText("application/x-ndjson", "sales.jsonl", RECORDS) },
    { name: "Records of different shapes", show: byText("application/x-ndjson", "events.jsonl", EVENTS) },
    { name: "JSON", show: byText("application/json", "weekly-sales.json", JSON_FILE) },
    { name: "JSON with a mistake", show: byText("application/json", "broken.json", '{"report": "Weekly sales"\n "week": 51}') },
    { name: "PDF", show: byAddress("report.pdf", "application/pdf", 2601) },
    { name: "PDF with a password", show: byAddress("locked.pdf", "application/pdf", 2628) },
    { name: "Damaged PDF", show: byAddress("damaged.pdf", "application/pdf", 9) },
    { name: "Picture", show: () => <div className="w-full min-w-0"><ContentRenderer contentType="image/png" contentUrl={PICTURE} fileName="harbor.png" sizeBytes={640 * KB} /></div> },
    { name: "Drawing (SVG)", show: byText("image/svg+xml", "logo.svg", LOGO) },
    { name: "Wide diagram", show: byText("text/vnd.graphviz", "steps.dot", GRAPH) },
    { name: "Diagram with a mistake", show: byText("text/vnd.graphviz", "mistake.dot", "digraph {\n  a -> -> b\n}") },
    { name: "Chart", show: byText("application/vnd.vegalite+json", "sales.vl.json", CHART) },
    { name: "Chart without its numbers", show: byText("application/vnd.vegalite+json", "lost.vl.json", LOST_CHART) },
    { name: "Animation", show: byText("application/vnd.lottie+json", "dot.lottie.json", MOTION) },
    { name: "Text page", show: byText("text/markdown", "weekly-sales.md", PAGE) },
    { name: "Plain text", show: byText("text/plain", "notes.txt", `Ask Lena about Store 118.\nStock is counted on Monday.\n${LONG_WORD.repeat(4)}`) },
    { name: "Code", show: byText("application/sql", "weekly-sales.sql", SQL) },
    { name: "Slides", show: () => <Served><HtmlRenderer content={DECK} pdfUrl={`${FILES}/failed/pdf`} /></Served> },
    { name: "Making a PDF", show: () => <Served><HtmlRenderer content="<!doctype html><title>Report</title><p>Weekly sales" pdfUrl={`${FILES}/slow/pdf`} /></Served> },
    { name: "Sound that does not play", show: () => <div className="w-full min-w-0"><ContentRenderer contentType="audio/mpeg" contentUrl="data:audio/mpeg;base64,AAAA" fileName="call.mp3" sizeBytes={3 * MB} /></div> },
    { name: "Nothing in it", show: byText("text/plain", "empty.txt", "") },
    { name: "No viewer for it", show: () => <Framed name="photos.zip"><NoPreview kind="ZIP archive" size={48 * MB} /></Framed> },
    { name: "Too large", show: () => <Framed name="history.csv"><TooLargeToShow size={141 * MB} limit={32 * MB} /></Framed> },
    { name: "Not loaded", show: () => <Framed name="lost.csv"><FileNotLoaded details="HTTP 500" onRetry={() => {}} /></Framed> },
    { name: "Deleted", show: () => <Framed name="gone.csv"><FileNotLoaded gone /></Framed> },
    { name: "Over the whole window", show: () => <Whole /> },
    { name: "Preview window", show: () => <Preview id="gallery-sales" name="weekly-sales-by-store.csv" size={18 * KB} label="Preview the file" /> },
    { name: "Preview that is not loaded", show: () => <Preview id="gallery-lost" name="lost.csv" size={18 * KB} label="Preview a lost file" /> },
  ],
};
