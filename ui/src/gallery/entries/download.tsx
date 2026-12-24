import { useState } from "react";

import { UnmadeDialog, type Unmade } from "@/components/StandaloneDownload";
import { DownloadControl } from "@/components/download/DownloadControl";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { useDownload, type Download, type DownloadEnd, type DownloadJob, type MissingPart } from "@/components/download/useDownload";
import { Button } from "@/components/ui/button";
import type { DownloadKind } from "@/lib/download";
import { LONG_NAME, type GalleryEntry } from "../types";

const MB = 1024 * 1024;
const wait = (ms: number, signal?: AbortSignal) => new Promise<void>((done, stop) => {
  const t = setTimeout(done, ms);
  signal?.addEventListener("abort", () => { clearTimeout(t); stop(new Error("Stopped")); });
});

const PARTS: MissingPart[] = [
  { url: "https://tiles.example.com/2026/{z}/{x}/{y}.png", reason: "could not be fetched: refused" },
  { url: "https://images.example.com/logo.svg", reason: "could not be fetched: not found" },
];
const FIFTY: MissingPart[] = Array.from({ length: 50 }, (_, i) => PARTS[i] ?? { url: `https://images.example.com/2026/stores/photo-${i}.jpg`, reason: "larger than one file may be" });

/** Reads 4.2 MB in steps, then ends the way it is told. */
const job = (end: DownloadEnd | null, { known = true, prepares = true }: { known?: boolean; prepares?: boolean } = {}): DownloadJob => async (report, signal) => {
  const total = 4.2 * MB;
  if (prepares) {
    report({ phase: "preparing" });
    await wait(600, signal);
  }
  if (end && ("why" in end || "asked" in end)) return end;
  for (let share = 0; share <= 1; share += 0.2) {
    report({ phase: "downloading", received: Math.min(total, total * share), total: known ? total : null });
    await wait(200, signal);
  }
  report({ phase: "downloading", received: total, total: known ? total : null });
  return end;
};

const TRIES: { label: string; run: DownloadJob; kind?: DownloadKind }[] = [
  { label: "Saved", run: job(null) },
  { label: "Size not known", run: job(null, { known: false }) },
  { label: "Parts missing", run: job({ missing: FIFTY }) },
  { label: "Server error", run: job({ why: "Something went wrong on our side. Try again in a minute. If it keeps happening, tell an administrator." }) },
  { label: "No connection", run: job({ why: "Your connection dropped. Check that you are online, then try again.", lost: true }) },
  { label: "Too many", run: job({ why: "", wait: 5 }) },
];

function Live() {
  const download = useDownload();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <DownloadControl progress={download.progress} variant="default" onClick={() => void download.run("Weekly sales by store.html", job(null), "a", "offline")} onOriginal={() => void download.run("Weekly sales by store.jsx", job(null, { prepares: false }), "a", "original")} />
      {TRIES.map((t) => <Button key={t.label} variant="outline" disabled={download.busy} onClick={() => void download.run("Weekly sales by store.html", t.run, "a", "offline")}>{t.label}</Button>)}
      <DownloadStatus download={download} onOriginal={() => void download.run("Weekly sales by store.jsx", job(null, { prepares: false }), "a", "original")} />
    </div>
  );
}

const nothing = () => {};
const REST: Download = { name: "Weekly sales by store.html", key: "a", kind: "offline", progress: null, busy: false, failure: null, lost: false, waitUntil: null, saved: null, run: async () => {}, retry: nothing, cancel: nothing, dismiss: nothing };

/** A card that stands still. A window is what it is drawn in, so several fit on one page. */
function Still(props: Partial<Download>) {
  return (
    <div role="dialog" aria-label="A window" className="w-full min-w-0 max-w-100 *:data-[slot=download-card]:static! *:data-[slot=download-card]:w-full! *:data-[slot=download-card]:max-w-full!">
      <DownloadStatus download={{ ...REST, ...props }} onOriginal={nothing} />
    </div>
  );
}

function Ask({ label, unmade }: { label: string; unmade: Unmade }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>{label}</Button>
      {open && <UnmadeDialog unmade={unmade} onClose={() => setOpen(false)} onOriginal={() => setOpen(false)} />}
    </>
  );
}

export const download: GalleryEntry = {
  id: "download",
  title: "Download",
  covers: [],
  use: "DownloadControl starts a download and DownloadStatus is its card: how far it is, with Cancel, and what came of it. Both take useDownload. For an asset, useStandaloneDownload also knows the offline copy, the original file, and the questions when there is no copy.",
  avoid: "Do not show progress inside the button: there is no room for Cancel or for a reason. Do not ask each time which file is wanted: most people want the offline copy, and the arrow holds the other.",
  specimens: [
    { name: "A page with both files", show: () => <Live /> },
    { name: "One file, and off", show: () => <><DownloadControl progress={null} onClick={nothing} /><DownloadControl progress={null} onClick={nothing} disabled title="Another file is downloading" /><DownloadControl progress={null} onClick={nothing} icon /><DownloadControl progress={{ phase: "preparing" }} onClick={nothing} onOriginal={nothing} /></> },
    { name: "Preparing", show: () => <Still busy progress={{ phase: "preparing" }} /> },
    { name: "Under way, 42%", show: () => <Still busy progress={{ phase: "downloading", received: 1.8 * MB, total: 4.2 * MB }} /> },
    { name: "Size not known", show: () => <Still busy name={`${LONG_NAME}.html`} progress={{ phase: "downloading", received: 12.4 * MB, total: null }} /> },
    { name: "Finished", show: () => <Still saved={{ bytes: 4.2 * MB, missing: [] }} /> },
    { name: "The original file", show: () => <Still kind="original" name="Weekly sales by store.jsx" saved={{ bytes: 8200, missing: [] }} /> },
    { name: "One part missing", show: () => <Still saved={{ bytes: 4.2 * MB, missing: PARTS.slice(0, 1) }} /> },
    { name: "50 parts missing", show: () => <Still saved={{ bytes: 31.8 * MB, missing: FIFTY }} /> },
    { name: "Server error", show: () => <Still failure="Something went wrong on our side. Try again in a minute. If it keeps happening, tell an administrator." /> },
    { name: "No connection", show: () => <Still lost failure="Your connection dropped. Check that you are online, then try again." /> },
    { name: "Before it starts", show: () => (
      <>
        <Ask label="Live data" unmade={{ because: "platform-data", reasons: ["it calls an endpoint, which answers it only from the platform"] }} />
        <Ask label="Too large" unmade={{ because: "too-large", reasons: [] }} />
        <Ask label="Could not be made" unmade={{ because: "build", reasons: ['imports "lodash", which is not one of the libraries a page may use'] }} />
      </>
    ) },
  ],
};
