import { useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight, CircleCheck, CircleX } from "lucide-react";

import type { Accessibility, AccessibilityProblem, Capture, CaptureView, Impact } from "@/api/sites/captures";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { sizeWord } from "./captureForm";

// What was found on a page while its picture was taken. Addresses, element
// names and what a rule says come from the page, so they are only ever text.

const FEW = 5;
const LEVEL: Record<Impact, { word: string; look: string }> = { critical: { word: "Critical", look: "text-destructive" }, serious: { word: "Serious", look: "text-destructive" }, moderate: { word: "Moderate", look: "text-warn" }, minor: { word: "Minor", look: "text-muted-foreground" } };
const LEVELS = Object.keys(LEVEL) as Impact[];

const Part = ({ title, children }: { title: string; children: ReactNode }) => <section className="grid gap-1"><h3 className="font-semibold">{title}</h3>{children}</section>;

function useFew<T>(items: T[]) {
  const [all, setAll] = useState(false);
  const more = items.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(items.length)}`}</Button>;
  return { shown: all ? items : items.slice(0, FEW), more };
}

const GONE = "Not found (404)";
const why = (f: { status?: number; reason?: string }) => (f.status === 404 ? GONE : f.reason || (f.status ? `The server answered ${f.status}` : "The connection dropped"));

/** The problems of the page itself, the worst first. */
export function Warnings({ capture, view, signIn }: { capture: Capture; view: CaptureView; signIn: boolean }) {
  const f = capture.found;
  if (!f) return null;
  const wide = view.wider_than_screen && view.page_width;
  return (
    <>
      {f.not_found && <Note tone="warn" title={`There is no page ${capture.path.slice(0, 300)}.`}>The picture shows what visitors see instead.</Note>}
      {f.status >= 500 && <Note tone="error" title={`The page answered with an error (${f.status}).`}>Visitors see the same error.</Note>}
      {signIn && <Note tone="warn" title="This may be the sign-in page of the application.">Sign in, then take the picture again.</Note>}
      {!f.settled && <Note tone="warn" title="The page was still loading after 45 seconds.">The picture shows the page at that moment.</Note>}
      {wide && <Note tone="warn" title={`The page is too wide for this screen (${sizeWord(view.size ?? "").toLowerCase()}).`}>It is {sayCount(view.page_width!)} pixels wide. People have to scroll sideways.</Note>}
    </>
  );
}

export function Files({ capture, view }: { capture: Capture; view: CaptureView }) {
  const failed = capture.found?.failed ?? [];
  const loaded = view.loaded ?? capture.found?.loaded;
  return (
    <>
      {failed.length > 0 && <NotLoadedFiles files={failed} />}
      {(loaded?.files ?? []).length > 0 && <LoadedFiles files={loaded!.files} total={loaded!.total} />}
    </>
  );
}

function NotLoadedFiles({ files }: { files: NonNullable<Capture["found"]>["failed"] }) {
  const { shown, more } = useFew(files);
  return (
    <Part title={`${plural(files.length, "file")} did not load`}>
      <ul>{shown.map((x) => <li key={x.url} className="flex items-start gap-2 border-b py-1.5 last:border-b-0"><CircleX aria-hidden className="mt-0.5 size-3.75 shrink-0 text-destructive" /><span className="min-w-0 wrap-anywhere"><span className="font-mono text-code">{x.url}</span><span className="block text-muted-foreground">{why(x)}</span></span></li>)}</ul>
      {more}
    </Part>
  );
}

function LoadedFiles({ files, total }: { files: { url: string }[]; total?: number }) {
  const [open, setOpen] = useState(false);
  const Sign = open ? ChevronDown : ChevronRight;
  return (
    <section>
      <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={open} onClick={() => setOpen(!open)}><Sign aria-hidden />{plural(total ?? files.length, "file")} loaded</Button>
      {open && <ul className="max-h-60 overflow-y-auto">{files.map((x) => <li key={x.url} className="border-b py-1 font-mono text-code wrap-anywhere last:border-b-0">{x.url}</li>)}</ul>}
    </section>
  );
}

export function Saved({ capture }: { capture: Capture }) {
  if (!capture.asked.allow_writes) return null;
  const writes = capture.found?.writes ?? [];
  if (writes.length === 0) return <Part title="Data the page saved"><p className="text-muted-foreground">The page did not save anything.</p></Part>;
  const good = (status: number) => status < 400;
  return (
    <Part title="Data the page saved">
      <ul>{writes.map((w, i) => { const Sign = good(w.status) ? CircleCheck : CircleX; return <li key={i} className="flex items-center gap-2 border-b py-1.5 last:border-b-0"><Sign aria-hidden className={cn("size-3.75 shrink-0", good(w.status) ? "text-ok" : "text-destructive")} /><span className="min-w-0 flex-1 wrap-anywhere">{w.endpoint}</span><span className="text-muted-foreground">{good(w.status) ? "Saved" : `Refused (${w.status})`}</span></li>; })}</ul>
      {writes.some((w) => good(w.status)) && <p className="text-muted-foreground">This data is in {capture.environment} now. Delete it if you do not need it.</p>}
    </Part>
  );
}

function counts({ by_impact, total, problems }: Accessibility): string {
  if (total > problems.length) return `${sayCount(total)} problems. The ${problems.length} most serious are listed.`;
  return `${plural(total, "problem")}: ${LEVELS.filter((k) => by_impact[k]).map((k) => `${by_impact[k]} ${LEVEL[k].word.toLowerCase()}`).join(", ")}.`;
}

/** What makes the page hard to use for people with disabilities, each with where it is. */
export function AccessibilityFound({ found, shown: marked, onShow, onAgain }: { found: Accessibility; shown: AccessibilityProblem | null; onShow: (problem: AccessibilityProblem | null) => void; onAgain: () => void }) {
  const { shown, more } = useFew(found.problems);
  if (found.error) return <Part title="Accessibility"><p>The page could not be checked. The picture is complete. <Button type="button" variant="link" className="px-1" onClick={onAgain}>Check again</Button></p></Part>;
  if (found.total === 0) return <Part title="Accessibility"><p className="flex items-center gap-1.5 text-ok"><CircleCheck aria-hidden className="size-3.5" />No problems found</p><p className="text-muted-foreground">Some problems can only be found by a person, for example a picture with the wrong description.</p></Part>;
  return (
    <Part title="Accessibility">
      <p className="text-muted-foreground">{counts(found)}</p>
      <ul>
        {shown.map((p) => {
          const on = p === marked;
          return (
            <li key={`${p.rule}${p.selectors[0]}`} className="flex items-start gap-2 border-b py-1.5 last:border-b-0">
              <span className="min-w-0 flex-1 wrap-anywhere"><b className={cn("font-medium", LEVEL[p.impact]?.look)}>{LEVEL[p.impact]?.word ?? p.impact}</b> {p.help}<span className="block text-muted-foreground"><span className="font-mono text-code">{p.rule}</span>, {plural(p.elements, "element")}: {p.selectors.slice(0, 3).join(", ")}{p.elements > 3 && ` and ${p.elements - 3} more`}</span></span>
              <Button type="button" variant="outline" aria-pressed={on} aria-label={`${on ? "Hide" : "Show"} in the picture: ${p.help}`} onClick={() => onShow(on ? null : p)}>{on ? "Hide" : "Show"}</Button>
            </li>
          );
        })}
      </ul>
      {more}
    </Part>
  );
}
