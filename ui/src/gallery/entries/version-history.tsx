import * as React from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import type { AssetVersion } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import type { WhoMade } from "@/components/ui/versions";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

// Loaded when it is drawn: the windows need a browser, and Playwright reads
// this file outside one.
const VersionHistoryPanel = React.lazy(() => import("@/components/VersionHistoryPanel").then((m) => ({ default: m.VersionHistoryPanel })));
const VersionCompareDialog = React.lazy(() => import("@/components/VersionCompareDialog").then((m) => ({ default: m.VersionCompareDialog })));

const SAID = ["Added returns to the weekly table", "Fixed the total for closed stores", "New chart: sales against last year", "Changed the date range to the last full week", "Shorter introduction", "Renamed Region to District", "", "Took out the draft note at the top"];
const LONG = "Reworked the whole report after the review with the district managers: returns, exchanges and gift card redemptions are now separate columns, closed and seasonal stores are listed at the end, and the introduction explains how to read each chart. ".repeat(2).slice(0, 500);
const PEOPLE = ["priya.shah@example.com", "weekly-report", "assistant", "alex.rivera@example.com", "zoe.angstrom@example.com"];
const NAMES: Record<string, { name: string; kind?: "automation" | "assistant" }> = {
  "priya.shah@example.com": { name: "Priya Shah" },
  "weekly-report": { name: "Weekly report automation", kind: "automation" },
  assistant: { name: "Claude, for Priya Shah", kind: "assistant" },
  "alex.rivera@example.com": { name: "Alex Rivera" },
  "zoe.angstrom@example.com": { name: "Zoë Ångström-Núñez" },
};
const whoOf: WhoMade = (v) => ({ email: v.created_by, ...NAMES[v.created_by] });

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

function make(n: number, contentType: string, change: Partial<AssetVersion> = {}): AssetVersion[] {
  return Array.from({ length: n }, (_, i) => ({
    id: `v${n - i}`, asset_id: "gallery", version: n - i, s3_key: "", s3_bucket: "", content_type: contentType, size_bytes: 48_200 - i * 131,
    created_by: PEOPLE[i % 5]!, change_summary: SAID[i % SAID.length]!, created_at: ago(i === 0 ? 25 : i * i * 47 + i * 190),
    metadata: i === 4 && n > 5 ? { truncated: true, limit_applied: 100_000, limit_unit: "rows" } : undefined,
    ...change,
  }));
}

/** A report whose table, one total and last line change now and then. */
function page(version: number): string {
  const since = (n: number) => version >= n;
  const rows = Array.from({ length: 26 }, (_, i) => `  <tr><td>Store ${101 + i}</td><td>${(41_200 + i * 977 + (i === 15 && since(12) ? 2555 : 0)).toLocaleString("en-US")}</td></tr>`);
  return [
    "<h2>Weekly sales by store</h2>",
    `<p>Sales for the last full week${since(9) ? ", Monday to Sunday" : ""}.</p>`,
    since(11) ? '<table class="wide">' : "<table>",
    `  <tr><th>Store</th><th>Sales</th>${since(12) ? "<th>Returns</th>" : ""}</tr>`,
    ...rows,
    "</table>",
    since(12) ? "<p>Closed and seasonal stores are listed at the end.</p>" : "<p>Closed stores are not included.</p>",
    "<p>Questions: ask the sales team.</p>",
  ].join("\n");
}
const huge = (version: number) => Array.from({ length: 4000 }, (_, i) => `Row ${i + 1}: ${i % 2 ? i * 7 : i * version}`).join("\n");

/** What a version holds. Null is one that could not be read. */
type Read = (version: number) => string | null;

/** Reading one again, after it could not be read, works. */
let served: Promise<unknown> | undefined;
const serve = () => (served ??= Promise.all([import("@/mocks/browser"), import("msw")]).then(([{ worker }, { http, HttpResponse }]) =>
  worker.use(http.get("/api/v1/portal/assets/gallery/versions/:version/content", ({ params }) => HttpResponse.text(page(Number(params.version) - 80))))));

function Client({ read, versions, children }: { read?: Read; versions: AssetVersion[]; children: React.ReactNode }) {
  const [client] = React.useState(() => {
    const made = new QueryClient({ defaultOptions: { queries: { retry: false, retryOnMount: false, staleTime: Infinity } } });
    for (const { version } of read ? versions : []) {
      const queryKey = ["version-content", "gallery", "asset", version];
      const text = read!(version);
      if (text === null) made.getQueryCache().build(made, { queryKey }).setState({ status: "error", error: new Error("not read") });
      else made.setQueryData(queryKey, text);
    }
    return made;
  });
  React.useEffect(() => void serve(), []);
  return <QueryClientProvider client={client}><div className="w-full min-w-0">{children}</div></QueryClientProvider>;
}

interface AssetProps {
  versions: AssetVersion[];
  read?: Read;
  published?: number;
  fails?: boolean;
  reader?: boolean;
}

function Asset({ versions: start, read = page, published, fails, reader }: AssetProps) {
  const [versions, setVersions] = React.useState(start);
  const failing = React.useRef(fails);
  const run = async (version: number, why: string) => {
    await new Promise((done) => setTimeout(done, 500));
    if (failing.current) {
      failing.current = false;
      throw new Error("not saved");
    }
    setVersions((now) => [{ ...now.find((v) => v.version === version)!, id: `v${now.length + 1}`, version: now.length + 1, created_by: PEOPLE[0]!, created_at: ago(0), change_summary: why || `Went back to version ${version}` }, ...now]);
  };
  return (
    <Client read={read} versions={start}>
      <VersionHistoryPanel versions={versions} currentVersion={versions[0]!.version} isLoading={false} compare={{ assetId: "gallery", assetName: "Weekly sales by store", contentType: start[0]!.content_type }} publishedVersion={published} whoOf={whoOf} goBack={reader ? undefined : { run, asksWhy: true }} />
    </Client>
  );
}

function Asked() {
  const [open, setOpen] = React.useState(false);
  const versions = make(12, "text/html");
  return (
    <Client read={page} versions={versions}>
      <Button type="button" variant="outline" onClick={() => setOpen(true)}>See the changes</Button>
      {open && <VersionCompareDialog file={{ kind: "asset", id: "gallery", name: "Weekly sales by store" }} contentType="text/html" versions={versions} currentVersion={11} waiting={12} pair={{ from: 11, to: 12 }} whoOf={whoOf} onClose={() => setOpen(false)} />}
    </Client>
  );
}

const HTML = "text/html";
const none = () => {};

export const versionHistory: GalleryEntry = {
  id: "version-history",
  title: "Version history, compare and view",
  covers: ["versions"],
  use: "Where something is saved more than once: who changed it, when and what they said, what is different, and a way back to an earlier version.",
  avoid: "Not for what happened to a thing apart from its content, such as who it was shared with. That is its history.",
  specimens: [
    { name: "A page", show: () => <Asset versions={make(12, HTML)} published={9} /> },
    { name: "Someone who can view", show: () => <Asset versions={make(2, HTML)} reader /> },
    { name: "One version", show: () => <Asset versions={make(1, HTML)} /> },
    { name: "Many", show: () => <Asset versions={make(250, HTML)} published={241} /> },
    { name: "The longest", show: () => <Asset versions={make(2, HTML, { change_summary: LONG, created_by: `${LONG_NAME} ${LONG_WORD}` })} /> },
    { name: "Going back fails", show: () => <Asset versions={make(3, HTML)} fails /> },
    { name: "4,000 lines changed", show: () => <Asset versions={make(2, "text/plain")} read={huge} /> },
    { name: "One could not be loaded", show: () => <Asset versions={make(2, HTML).map((v) => ({ ...v, version: v.version + 90 }))} read={(v) => (v === 92 ? page(12) : null)} /> },
    { name: "A workbook", show: () => <Asset versions={make(2, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")} /> },
    { name: "From an approval request", show: () => <Asked /> },
    { name: "Loading", show: () => <Client versions={[]}><VersionHistoryPanel versions={[]} currentVersion={0} isLoading /></Client> },
    { name: "Could not be loaded", show: () => <Client versions={[]}><VersionHistoryPanel versions={[]} currentVersion={0} isLoading={false} failed onRetry={none} /></Client> },
  ],
};
