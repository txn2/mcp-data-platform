import * as React from "react";
import { Bot, ChevronDown, Zap } from "lucide-react";

import { versionContentUrl, type FileVersion, type StoredFile } from "@/api/portal/hooks/fileVersions";
import { authHeaders } from "@/api/portal/client";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { saveDownload, useDownload } from "@/components/download/useDownload";
import { withSession } from "@/lib/desktopApp";
import { completeVersion, findVersions, newestFirst, versionName, whyIncomplete, type VersionMarks } from "@/lib/documentVersions";
import { sayWhen } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Badge } from "./badge";
import { Button } from "./button";
import { boxClass } from "./field";
import { Note } from "./say";
import { Sheet } from "./sheet";
import { TextAreaField } from "./text-field";
import { KindPicture, PersonPicture, When, type WhoProps } from "./values";

/** Who made a version. The server gives an address; a page that knows more says it. */
export type WhoMade = (v: FileVersion) => Pick<WhoProps, "name" | "email" | "kind">;

export const byAddress: WhoMade = (v) => ({ email: v.created_by });

export function madeBy(v: FileVersion, whoOf: WhoMade): string {
  const { name, email } = whoOf(v);
  return name || email || "Unknown";
}

const OTHERS = { automation: Zap, assistant: Bot };

export function VersionPicture({ version, whoOf }: { version: FileVersion; whoOf: WhoMade }) {
  const { name, email = "", kind } = whoOf(version);
  const other = kind === "automation" || kind === "assistant" ? OTHERS[kind] : null;
  return other ? <KindPicture icon={other} size="large" /> : <PersonPicture name={name} email={email || name || "?"} size="large" />;
}

/** What sets a version apart from the others. */
export function VersionTags({ version, marks }: { version: FileVersion; marks: VersionMarks }) {
  const n = version.version;
  return (
    <>
      {n === marks.waiting && <Badge variant="muted">Waiting for approval</Badge>}
      {n === marks.current && n !== marks.waiting && <Badge>Current</Badge>}
      {!completeVersion(version) && <Badge variant="secondary">Incomplete</Badge>}
      {n === marks.published && <Badge variant="secondary" data-testid={`version-published-${n}`}>Live</Badge>}
    </>
  );
}

/** Every window about versions is the same size, so that one opens over another without either showing past it. */
export const VERSION_WINDOW = "md:h-[calc(100dvh-3.5rem)]";

/** Downloads versions one at a time, and says when one could not be. */
export function useVersionDownload(file: StoredFile | undefined) {
  const download = useDownload();
  const get = (version: number) => {
    if (!file) return;
    const open = () => withSession(() => fetch(versionContentUrl(file.id, version, file.kind), { credentials: "include", headers: authHeaders() }));
    void download.run(file.name, saveDownload(open, file.name));
  };
  return { get, busy: download.busy, status: <DownloadStatus download={download} /> };
}

const STEP = 50;

interface ChoiceProps {
  label: "Before" | "After";
  versions: FileVersion[];
  value: number;
  /** The version on the other side, which cannot be chosen here too. */
  other: number;
  marks: VersionMarks;
  whoOf: WhoMade;
  onChange: (version: number) => void;
}

/** One side of a comparison, chosen from all versions in a window of its own. */
export function VersionChoice({ label, versions, value, marks, whoOf, onChange, other }: ChoiceProps) {
  const [open, setOpen] = React.useState(false);
  const id = React.useId();
  const chosen = versions.find((v) => v.version === value);
  if (!chosen) return null;
  const said = `${versionName(chosen, marks)} · ${sayWhen(new Date(chosen.created_at))}`;
  return (
    <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-1">
      <span id={id} className="font-semibold">{label}</span>
      <Button type="button" variant="outline" aria-haspopup="dialog" aria-label={`${label}: ${said}`} className="h-field w-full justify-between border-input px-2.5 font-normal" onClick={() => setOpen(true)}>
        <span className="truncate">{said}</span><ChevronDown aria-hidden />
      </Button>
      <span className="truncate text-xs text-muted-foreground">{[madeBy(chosen, whoOf), chosen.change_summary].filter(Boolean).join(": ")}</span>
      {open && (
        <Chooser label={label} versions={versions} value={value} other={other} marks={marks} whoOf={whoOf} onClose={() => setOpen(false)} onChange={(v) => { setOpen(false); onChange(v); }} />
      )}
    </div>
  );
}

function Chooser({ label, versions, value, other, marks, whoOf, onChange, onClose }: ChoiceProps & { onClose: () => void }) {
  const [typed, setTyped] = React.useState("");
  const [shown, setShown] = React.useState(STEP);
  const list = React.useRef<HTMLUListElement>(null);
  const found = findVersions(newestFirst(versions), typed, (v) => madeBy(v, whoOf), marks);
  const more = () => {
    const first = shown;
    setShown(shown + STEP);
    setTimeout(() => list.current?.querySelectorAll("button")[first]?.focus());
  };
  return (
    <Sheet open wide dirty={false} className={VERSION_WINDOW} title={`Select version: ${label.toLowerCase()}`} onClose={onClose} footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <FindVersion by="number, person, date or words" value={typed} none={found.length === 0} onChange={(next) => { setTyped(next); setShown(STEP); }} />
        <ul ref={list} className="grid divide-y empty:hidden">
          {found.slice(0, shown).map((v) => <Offer key={v.version} version={v} marks={marks} whoOf={whoOf} chosen={v.version === value} reason={whyNot(v, other)} onChoose={() => onChange(v.version)} />)}
        </ul>
        {found.length > shown && <div><Button type="button" variant="outline" onClick={more}>Show {Math.min(STEP, found.length - shown)} more of {found.length - shown}</Button></div>}
      </div>
    </Sheet>
  );
}

/** The search over a list of versions, and what it says when none matches. */
export function FindVersion({ by, value, none, onChange }: { by: string; value: string; none: boolean; onChange: (typed: string) => void }) {
  return (
    <>
      <input type="search" className={cn(boxClass, "[&::-webkit-search-cancel-button]:hidden")} aria-label="Search versions" placeholder={`Search by ${by}`} value={value} onChange={(e) => onChange(e.target.value)} />
      {none && <p role="status" className="py-1 text-muted-foreground wrap-anywhere">No versions match “{value.trim()}”.</p>}
    </>
  );
}

function whyNot(v: FileVersion, other: number): string {
  if (v.version === other) return "Already selected";
  return completeVersion(v) ? "" : "Incomplete, so it cannot be compared";
}

function Offer({ version: v, marks, whoOf, chosen, reason, onChoose }: { version: FileVersion; marks: VersionMarks; whoOf: WhoMade; chosen: boolean; reason: string; onChoose: () => void }) {
  return (
    <li>
      <button
        type="button"
        aria-pressed={chosen}
        aria-disabled={reason ? true : undefined}
        className="grid min-h-11 w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5 px-2.5 py-2 text-left outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring aria-disabled:cursor-default aria-disabled:hover:bg-transparent aria-pressed:bg-selected"
        onClick={() => { if (!reason) onChoose(); }}
      >
        <span className={cn("font-semibold", reason && "text-muted-foreground")}>{versionName(v, marks)}</span>
        <span className="line-clamp-2 text-muted-foreground wrap-anywhere">
          {reason || [sayWhen(new Date(v.created_at)), madeBy(v, whoOf), v.change_summary].filter(Boolean).join(" · ")}
        </span>
      </button>
    </li>
  );
}

/** Making an earlier version the current one. */
export interface GoBack {
  /** Refuse the promise when it did not work: the question stays open and says so. */
  run: (version: number, why: string) => Promise<void>;
  /** Whether what is written as the reason is kept. Without it, none is asked for. */
  asksWhy?: boolean;
}

const MOST_WHY = 500;

export function GoBackQuestion({ version, next, published, goBack, onClose, onDone }: {
  version: FileVersion;
  /** The number the new version gets. */
  next: number;
  /** The version visitors are shown, where one is chosen for them. */
  published?: number;
  goBack: GoBack;
  onClose: () => void;
  onDone: () => void;
}) {
  const [why, setWhy] = React.useState("");
  const run = async () => {
    try {
      await goBack.run(version.version, why.trim());
    } catch {
      throw new Error("The version could not be restored. Try again.");
    }
    onDone();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Restore version ${version.version}?`}
      confirmLabel="Restore"
      onConfirm={run}
      description={
        <div className="grid gap-3">
          {!completeVersion(version) && <Note tone="warn" title={`Version ${version.version} is incomplete.`}>{whyIncomplete(version)}. Some content may be missing.</Note>}
          <p>A new version {next} is created from it and becomes the current version. All other versions are kept.</p>
          {published !== undefined && published > 0 && <p>Visitors continue to see version {published} until you publish another one.</p>}
          {goBack.asksWhy && <TextAreaField label="Reason" rows={2} max={MOST_WHY} help="For example: the totals were wrong." value={why} onChange={setWhy} />}
        </div>
      }
    />
  );
}

/** "Priya Shah · 25 min ago", and how large it is where that matters. */
export function VersionMade({ version, whoOf, children }: { version: FileVersion; whoOf: WhoMade; children?: React.ReactNode }) {
  return <span className="text-muted-foreground wrap-anywhere"><bdi>{madeBy(version, whoOf)}</bdi> · <When at={version.created_at} />{children}</span>;
}
