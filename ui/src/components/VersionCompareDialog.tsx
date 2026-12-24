import { useMemo, useState, type ReactNode } from "react";
import { ArrowRight, CircleCheck, Download, FileCode, FileSpreadsheet, TriangleAlert } from "lucide-react";

import { useVersionContent, versionContentUrl, type FileVersion, type StoredFile } from "@/api/portal/hooks/fileVersions";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { exceedsInlineLimit, rendersFromURL, resolveRenderer } from "@/components/renderers/registry";
import { Button, IconButton } from "@/components/ui/button";
import { ComparedLines, PlaceSteps, usePlace } from "@/components/ui/compare";
import { ShowAs } from "@/components/ui/document-parts";
import { LoadingRows, Note, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { byAddress, useVersionDownload, VERSION_WINDOW, VersionChoice, type WhoMade } from "@/components/ui/versions";
import { useIsMobile } from "@/hooks/useIsMobile";
import { compareLines, countChanges, type CompareLine } from "@/lib/compare";
import { completeVersion, type ComparePair, type VersionMarks } from "@/lib/documentVersions";
import { plural, sayCount } from "@/lib/values";

// What two versions of an asset (#2600) or a resource (#2439) say differently.
// A version that holds only part of its content (an export cut at a limit) is
// never compared: what is missing would read as removed.

export { completeVersion, type ComparePair };

/** comparable reports whether a file's versions are text a line diff reads: every kind the viewers draw from its text. */
export function comparable(contentType: string, fileName?: string): boolean {
  return !rendersFromURL(contentType, fileName);
}

/** hasRenderedText reports whether an asset's versions have words apart from their markup. */
export function hasRenderedText(contentType: string): boolean {
  const ct = contentType.toLowerCase();
  return ct.includes("html") || ct.includes("jsx") || ct.includes("svg");
}

const BLOCK_END = /<\/(p|div|li|h[1-6]|tr|td|th|section|article|header|footer|ul|ol|table|blockquote|pre|text|tspan|title)>/gi;

/** renderedText is the words a reader sees in markup, one block a line, the markup left out. */
export function renderedText(markup: string): string {
  const flattened = markup
    .replace(/<(script|style)\b[^>]*>[\s\S]*?<\/\1>/gi, "")
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(BLOCK_END, "\n");
  const text = new DOMParser().parseFromString(flattened, "text/html").body.textContent ?? "";
  return text
    .split("\n")
    .map((l) => l.replace(/\s+/g, " ").trim())
    .filter(Boolean)
    .join("\n");
}

export interface VersionCompareDialogProps {
  file: StoredFile;
  contentType: string;
  versions: FileVersion[];
  currentVersion: number;
  pair: ComparePair;
  onClose: () => void;
  /** The version somebody is asked to approve: the window is about its changes. */
  waiting?: number;
  whoOf?: WhoMade;
  /** Asks whether to go back to a version. Left out for someone who cannot. */
  onGoBack?: (version: number) => void;
}

export function VersionCompareDialog({ file, contentType, versions, currentVersion, pair, onClose, waiting, whoOf = byAddress, onGoBack }: VersionCompareDialogProps) {
  const [{ from, to }, setPair] = useState(pair);
  const marks: VersionMarks = { current: currentVersion, waiting };
  const choice = { versions, marks, whoOf };
  return (
    <Sheet
      open
      wide
      dirty={false}
      startAt="title"
      className={VERSION_WINDOW}
      title={waiting === undefined ? "Compare versions" : `Changes in version ${waiting}`}
      onClose={onClose}
      footer={
        <>
          {onGoBack && from !== currentVersion && <Button type="button" variant="outline" onClick={() => onGoBack(from)}>Go back to version {from}</Button>}
          <Button type="button" onClick={onClose}>Done</Button>
        </>
      }
    >
      <div data-testid="version-compare" className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <div className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-2 md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]">
          <VersionChoice {...choice} label="Before" value={from} other={to} onChange={(v) => setPair({ from: v, to })} />
          <IconButton label="Swap the two versions" className="mt-6.5" onClick={() => setPair({ from: to, to: from })}><ArrowRight aria-hidden /></IconButton>
          <div className="grid max-md:col-span-2"><VersionChoice {...choice} label="After" value={to} other={from} onChange={(v) => setPair({ from, to: v })} /></div>
        </div>
        <Compared key={`${from}-${to}`} file={file} contentType={contentType} versions={versions} from={from} to={to} />
      </div>
    </Sheet>
  );
}

interface ComparedProps {
  file: StoredFile;
  contentType: string;
  versions: FileVersion[];
  from: number;
  to: number;
}

function Compared(props: ComparedProps) {
  const { file, contentType, versions, from, to } = props;
  const pair = [from, to].map((n) => versions.find((v) => v.version === n));
  if (resolveRenderer({ contentType, fileName: file.name }).kind === "image") return <Pictures file={file} pair={pair} />;
  if (!comparable(contentType, file.name)) return <Apart {...props} />;
  if (pair.some((v) => v && exceedsInlineLimit(v.content_type, v.size_bytes, file.name))) {
    return <Apart {...props} title="Too large to compare here" text="Download both and compare them on your computer." />;
  }
  return <Texts {...props} />;
}

function Pictures({ file, pair }: { file: StoredFile; pair: (FileVersion | undefined)[] }) {
  return (
    <>
      <p>There are no words to compare, so both pictures are shown.</p>
      <div className="grid gap-3 md:grid-cols-2">
        {pair.map((v) => v && (
          <figure key={v.version} className="grid min-w-0 content-start gap-2 rounded-md border p-2.5">
            <ContentRenderer contentType={v.content_type} fileName={file.name} contentUrl={versionContentUrl(file.id, v.version, file.kind)} sizeBytes={v.size_bytes} />
            <figcaption className="text-muted-foreground">Version {v.version}</figcaption>
          </figure>
        ))}
      </div>
    </>
  );
}

/** Two versions that can only be compared outside the portal. */
function Apart({ file, contentType, from, to, title, text }: ComparedProps & { title?: string; text?: string }) {
  const download = useVersionDownload(file);
  const workbook = resolveRenderer({ contentType, fileName: file.name }).kind === "workbook";
  const said = workbook ? "Workbooks cannot be compared here" : "These files cannot be compared here";
  const todo = `Download both and compare them ${workbook ? "in Excel" : "on your computer"}. The version notes above describe each change.`;
  return (
    <>
      <Say icon={FileSpreadsheet} title={title ?? said} actions={[from, to].map((n) => <Button key={n} type="button" variant="outline" disabled={download.busy} onClick={() => download.get(n)}><Download aria-hidden />Version {n}</Button>)}>
        {text ?? todo}
      </Say>
      {download.status}
    </>
  );
}

function Texts(props: ComparedProps) {
  const { file, from, to } = props;
  const before = useVersionContent(file.id, from, file.kind);
  const after = useVersionContent(file.id, to, file.kind);
  const failed = [before, after].filter((q) => q.isError);
  if (failed.length > 0) {
    const both = failed.length === 2;
    const lost = before.isError ? from : to;
    return (
      <Say
        error
        icon={TriangleAlert}
        title={both ? `Versions ${from} and ${to} could not be read.` : `Version ${lost} could not be read.`}
        actions={<Button type="button" onClick={() => failed.forEach((q) => void q.refetch())}>Try again</Button>}
      >
        {!both && `Version ${lost === from ? to : from} is fine.`}
      </Say>
    );
  }
  if (before.data === undefined || after.data === undefined) return <LoadingRows rows={6} />;
  return <Differences {...props} before={before.data} after={after.data} />;
}

type Reading = "words" | "code";

function Differences({ file, contentType, versions, from, to, before, after }: ComparedProps & { before: string; after: string }) {
  const phone = useIsMobile();
  const hasWords = hasRenderedText(contentType);
  const [reading, setReading] = useState<Reading>(hasWords ? "words" : "code");
  const [side, setSide] = useState<"one" | "two">("one");
  const code = useMemo(() => compareLines(before, after), [before, after]);
  const words = useMemo(() => (hasWords ? compareLines(renderedText(before), renderedText(after)) : code), [hasWords, before, after, code]);
  const lines = reading === "words" ? words : code;
  const place = usePlace(lines);
  const { added, removed } = countChanges(lines);
  const { kind } = resolveRenderer({ contentType, fileName: file.name });
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {hasWords && <ShowAs label="What to compare" value={reading} onChange={setReading} options={[{ value: "words", label: "Words" }, { value: "code", label: "Code" }]} />}
        {!phone && <ShowAs label="Layout" value={side} onChange={setSide} options={[{ value: "one", label: "One column" }, { value: "two", label: "Side by side" }]} />}
        <span className="flex-1" />
        {place.count > 0 && <span role="status" data-testid="version-compare-stats"><span className="text-ok">{sayCount(added)} added</span>, <span className="text-destructive">{sayCount(removed)} removed</span></span>}
        <PlaceSteps place={place} />
      </div>
      {place.count === 0 ? <NoDifference from={from} to={to} code={code} onCode={() => setReading("code")} /> : (
        <>
          <Skipped versions={versions} from={from} to={to} />
          <div data-testid="version-compare-lines" className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ComparedLines key={reading} label="Changes" lines={lines} place={place} wrap side={side === "two" && !phone} code={reading === "code" && kind !== "markdown" && kind !== "text"} />
          </div>
        </>
      )}
    </>
  );
}

function NoDifference({ from, to, code, onCode }: { from: number; to: number; code: CompareLine[]; onCode: () => void }) {
  const { added, removed } = countChanges(code);
  const changed = Math.max(added, removed);
  if (changed === 0) {
    return (
      <Say icon={CircleCheck} title="These two are the same">
        Version {from} and version {to} have the same content. Someone saved without changing anything, or changed it back.
      </Say>
    );
  }
  return (
    <Say icon={FileCode} title="No words changed" actions={<Button type="button" onClick={onCode}>See the code</Button>}>
      Only the design is different: {plural(changed, "line")} {changed === 1 ? "was" : "were"} changed in the code.
    </Say>
  );
}

/** Changes made in a version that cannot be compared show up in the one after it. */
function Skipped({ versions, from, to }: Pick<ComparedProps, "versions" | "from" | "to">): ReactNode {
  const skipped = versions.filter((v) => !completeVersion(v) && v.version > Math.min(from, to) && v.version < Math.max(from, to)).map((v) => v.version).sort((a, b) => a - b);
  if (skipped.length === 0) return null;
  if (skipped.length === 1) return <Note>Version {skipped[0]} is incomplete and cannot be compared, so its changes are part of what you see here.</Note>;
  return <Note>Versions {skipped.join(", ")} are incomplete and cannot be compared, so their changes are part of what you see here.</Note>;
}
