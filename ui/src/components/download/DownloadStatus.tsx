import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { CircleCheck, Download as DownloadIcon, TriangleAlert, X, type LucideIcon } from "lucide-react";
import { Button, IconButton } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { percent, progressDetail, progressTitle, savedDetail } from "@/lib/download";
import { useOpenedFrom } from "@/lib/openedFrom";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import type { Download, MissingPart } from "./useDownload";

/** As many as the platform names. */
const NAMED = 50;

interface Card {
  state: "running" | "saved" | "partial" | "failed" | "wait";
  title: string;
  text: string;
}

function cardOf(d: Download, seconds: number): Card | null {
  if (d.progress) return { state: "running", title: progressTitle(d.progress), text: progressDetail(d.progress, d.kind) };
  if (d.waitUntil !== null) return { state: "wait", title: "Too many downloads at once", text: seconds > 0 ? `Try again in ${plural(seconds, "second")}.` : "You can try again now." };
  if (d.failure) return { state: "failed", title: "The download did not finish", text: d.failure };
  if (!d.saved) return null;
  const n = d.saved.missing.length;
  if (!n) return { state: "saved", title: "Downloaded", text: savedDetail(d.saved.bytes, d.kind) };
  const parts = n >= NAMED ? `${n} parts or more` : plural(n, "part");
  return { state: "partial", title: "Downloaded, with parts missing", text: `${parts} could not be put in the file. ${n === 1 ? "It shows" : "They show"} only when you are online.` };
}

const SIGNS: Record<Card["state"], [LucideIcon, string]> = {
  running: [DownloadIcon, "text-muted-foreground"],
  saved: [CircleCheck, "text-ok"],
  partial: [TriangleAlert, "text-warn"],
  failed: [TriangleAlert, "text-destructive"],
  wait: [TriangleAlert, "text-muted-foreground"],
};

/** The seconds left of a wait, counted down. */
function useSecondsLeft(until: number | null): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (until === null) return;
    setNow(Date.now());
    const tick = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(tick);
  }, [until]);
  return until === null ? 0 : Math.max(0, Math.ceil((until - now) / 1000));
}

/** The address without what a person does not need of it. */
const shortAddress = (url: string) => url.replace(/^https?:\/\//, "").replace(/[?#].*$/, "");

function Missing({ parts }: { parts: MissingPart[] }) {
  const [all, setAll] = useState(false);
  const list = useRef<HTMLUListElement>(null);
  useEffect(() => {
    if (all) list.current?.focus();
  }, [all]);
  if (!all) return <Button type="button" variant="link" className="justify-self-start px-0 no-underline hover:underline" onClick={() => setAll(true)}>{parts.length === 1 ? "What is missing?" : "See what is missing"}</Button>;
  return (
    <ul ref={list} tabIndex={0} aria-label="Missing parts" className="max-h-45 overflow-y-auto rounded-sm border px-2.5 py-1 outline-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-ring">
      {parts.map((p, i) => (
        <li key={`${i}-${p.url}`} className="border-t py-1 wrap-anywhere first:border-t-0">{shortAddress(p.url)}{p.reason && <span className="block text-xs text-muted-foreground">{p.reason}</span>}</li>
      ))}
      {parts.length >= NAMED && <li className="border-t py-1 text-muted-foreground">The first {NAMED} are listed. More may be missing.</li>}
    </ul>
  );
}

/** In an open window, the card is part of it: the rest of the page is out of use then. */
function usePlace() {
  const mark = useRef<HTMLSpanElement>(null);
  const [place, setPlace] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    setPlace(mark.current?.closest<HTMLElement>('[role="dialog"], [role="alertdialog"]') ?? document.body);
  }, []);
  return { mark: <span ref={mark} hidden />, place };
}

function Actions({ download, state, seconds, onOriginal, onStop }: { download: Download; state: Card["state"]; seconds: number; onOriginal?: () => void; onStop: () => void }) {
  if (state === "running") return <Button type="button" variant="outline" data-card="stop" onClick={onStop}>Cancel</Button>;
  if (state !== "failed" && state !== "wait") return null;
  const original = state === "failed" && !download.lost && download.kind === "offline" && onOriginal;
  return (
    <>
      {original && <Button type="button" variant="ghost" onClick={original}>Get the original file</Button>}
      <Button type="button" data-card="again" disabled={seconds > 0} onClick={download.retry}>Try again</Button>
    </>
  );
}

/** What the cursor is on goes away when the state changes: the next button of the card takes it. */
function useCardCursor(card: HTMLElement | null, state: string | undefined) {
  const held = useRef(false);
  useEffect(() => {
    if (!card || !held.current || card.contains(document.activeElement)) return;
    (card.querySelector<HTMLElement>("[data-card]:enabled") ?? card.querySelector<HTMLElement>("button"))?.focus();
  }, [card, state]);
  return { onFocus: () => { held.current = true; }, onBlur: (e: React.FocusEvent) => { if (e.relatedTarget) held.current = e.currentTarget.contains(e.relatedTarget); } };
}

/**
 * The card of a page's download (#3298): how far it is, with Cancel, and what
 * came of it. It stays until it is closed, the same on a phone and a computer.
 */
export function DownloadStatus({ download, onOriginal }: { download: Download; /** Downloads the file as it was saved instead. */ onOriginal?: () => void }) {
  const { mark, place } = usePlace();
  const seconds = useSecondsLeft(download.waitUntil);
  const [box, setBox] = useState<HTMLElement | null>(null);
  const card = cardOf(download, seconds);
  const cursor = useCardCursor(box, card?.state);
  const from = useOpenedFrom();
  const { busy } = download;
  // Where the cursor goes back to when the card closes: the button that started it.
  const remember = useRef(from.remember);
  useLayoutEffect(() => {
    if (busy && !document.activeElement?.closest('[data-slot="download-card"]')) remember.current();
  }, [busy]);
  const close = (then: () => void) => {
    const mine = box?.contains(document.activeElement);
    then();
    if (mine) from.goBack(box);
  };
  if (!card || !place) return mark;
  const [Sign, tone] = SIGNS[card.state];
  const failed = card.state === "failed";
  return (
    <>
      {mark}
      {createPortal(
        <section ref={setBox} role="group" data-slot="download-card" data-state={card.state} data-testid={failed ? "download-failure" : "download-status"} aria-label="Download" {...cursor} className="fixed right-5 bottom-5 z-40 grid w-90 max-w-[calc(100vw-1.5rem)] grid-cols-[minmax(0,1fr)] gap-2.25 rounded-md border bg-card px-3.5 py-3 text-card-foreground shadow-lg max-md:inset-x-3 max-md:bottom-17 max-md:w-auto">
          <div className="flex gap-2.5">
            <Sign aria-hidden className={cn("mt-0.5 size-4 shrink-0", tone)} />
            <Words card={card} name={download.name} failed={failed} />
            {card.state !== "running" && <IconButton label="Close" data-card="close" className="-mt-1 -mr-2" onClick={() => close(download.dismiss)}><X /></IconButton>}
          </div>
          {download.progress && <ProgressBar label={card.title} share={percent(download.progress)} />}
          {download.saved && download.saved.missing.length > 0 && <Missing parts={download.saved.missing} />}
          <div className="flex flex-wrap justify-end gap-2 empty:hidden">
            <Actions download={download} state={card.state} seconds={seconds} onOriginal={onOriginal} onStop={() => close(() => { download.cancel(); toast({ text: "Download canceled" }); })} />
          </div>
        </section>,
        place,
      )}
    </>
  );
}

function Words({ card, name, failed }: { card: Card; name: string; failed: boolean }): ReactNode {
  // A share that rises is not read out each time: the bar says it to whoever asks.
  const said = card.state === "running" ? card.title.replace(/, \d+%$/, "…") : card.title;
  return (
    <div className="min-w-0 flex-1">
      <span role="status" className="sr-only">{said}</span>
      <div className="font-semibold tabular-nums" aria-hidden>{card.title}</div>
      <div className="truncate" title={name}>{name}</div>
      <div role={failed ? "alert" : undefined} className="text-muted-foreground tabular-nums wrap-anywhere">{card.text}</div>
    </div>
  );
}
