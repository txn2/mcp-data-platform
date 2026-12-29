import { useState } from "react";
import { ArrowLeft, ArrowRight, Download, FileText, TriangleAlert } from "lucide-react";

import { useVersionContent, versionContentUrl, type FileVersion, type StoredFile } from "@/api/portal/hooks/fileVersions";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { exceedsInlineLimit, exceedsSourceLimit, rendersFromURL, resolveRenderer } from "@/components/renderers/registry";
import { Button, IconButton } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { ShowAs, useCopyText } from "@/components/ui/document-parts";
import { LoadingRows, Note, Say } from "@/components/ui/say";
import { Scrolls } from "@/components/ui/scrolls";
import { Sheet } from "@/components/ui/sheet";
import { byAddress, useVersionDownload, VERSION_WINDOW, VersionMade, VersionTags, type WhoMade } from "@/components/ui/versions";
import { formatBytes } from "@/lib/format";
import { completeVersion, newestFirst, versionBefore, whyIncomplete } from "@/lib/documentVersions";

type Mode = "page" | "code";

export interface VersionViewDialogProps {
  file: StoredFile;
  version: FileVersion;
  /** Shows what changed in a version; left out where there is nothing to compare it with. */
  onCompare?: (version: number) => void;
  onClose: () => void;
  /** All versions, to go to an older or a newer one from here. */
  versions?: FileVersion[];
  currentVersion?: number;
  publishedVersion?: number;
  whoOf?: WhoMade;
  /** Asks whether to go back to a version. Left out for someone who cannot. */
  onGoBack?: (version: number) => void;
}

/**
 * One version of an asset (#3161) or a resource (#2439), as people see it, with
 * its code one press away. Nothing in it changes the file.
 */
export function VersionViewDialog({ file, version: first, onClose, versions = [], currentVersion, publishedVersion, whoOf = byAddress, ...go }: VersionViewDialogProps) {
  const [version, setVersion] = useState(first);
  const download = useVersionDownload(file);
  const n = version.version;
  const get = () => download.get(n);
  return (
    <Sheet
      open
      wide
      dirty={false}
      startAt="title"
      className={VERSION_WINDOW}
      title={`Version ${n}`}
      onClose={onClose}
      footer={<Footer {...go} version={version} versions={versions} currentVersion={currentVersion} onClose={onClose} onDownload={carriesDownload(file, version) ? undefined : get} busy={download.busy} />}
    >
      <div data-testid="version-view" className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <div className="flex flex-wrap items-start gap-2">
          <div className="grid min-w-0 flex-[1_1_15rem] gap-1">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <VersionTags version={version} marks={{ current: currentVersion, published: publishedVersion }} />
              <VersionMade version={version} whoOf={whoOf} />
            </div>
            {version.change_summary && <Scrolls label="Changes" className="max-h-21 wrap-anywhere">{version.change_summary}</Scrolls>}
          </div>
          <Steps versions={versions} at={n} onStep={setVersion} />
        </div>
        {!completeVersion(version) && <Note tone="warn">This version is incomplete. {whyIncomplete(version)}.</Note>}
        <Body key={n} file={file} version={version} onDownload={get} />
      </div>
      {download.status}
    </Sheet>
  );
}

interface FooterProps extends Pick<VersionViewDialogProps, "version" | "currentVersion" | "onCompare" | "onGoBack" | "onClose"> {
  versions: FileVersion[];
  onDownload?: () => void;
  busy: boolean;
}

function Footer({ version, versions, currentVersion, onCompare, onGoBack, onClose, onDownload, busy }: FooterProps) {
  const n = version.version;
  const comparison = completeVersion(version) && versionBefore(versions, n);
  const back = currentVersion !== undefined && n !== currentVersion && onGoBack;
  return (
    <div className="flex flex-wrap justify-end gap-2 max-md:*:flex-1">
      {onDownload && <Button type="button" variant="ghost" className="md:mr-auto" disabled={busy} onClick={onDownload}><Download aria-hidden />Download</Button>}
      {onCompare && comparison && <Button type="button" variant="outline" onClick={() => onCompare(n)}>Changes</Button>}
      {back
        ? <Button type="button" className="max-md:basis-full" onClick={() => back(n)}>Restore this version</Button>
        : <Button type="button" onClick={onClose}>Done</Button>}
    </div>
  );
}

/** A viewer of a picture or a film, and what stands in for one too large, has a download of its own. */
const tooLarge = (file: StoredFile, v: FileVersion) => exceedsInlineLimit(v.content_type, v.size_bytes, file.name);
const carriesDownload = (file: StoredFile, v: FileVersion) => tooLarge(file, v) || rendersFromURL(v.content_type, file.name);

function Steps({ versions, at, onStep }: { versions: FileVersion[]; at: number; onStep: (v: FileVersion) => void }) {
  if (versions.length < 2) return null;
  const all = newestFirst(versions);
  const i = all.findIndex((v) => v.version === at);
  const older = all[i + 1];
  const newer = all[i - 1];
  return (
    <span className="flex">
      <IconButton label="Older version" reason={!older && "This is the first version"} onClick={() => older && onStep(older)}><ArrowLeft aria-hidden /></IconButton>
      <IconButton label="Newer version" reason={!newer && "This is the latest version"} onClick={() => newer && onStep(newer)}><ArrowRight aria-hidden /></IconButton>
    </span>
  );
}

function Body({ file, version: v, onDownload }: { file: StoredFile; version: FileVersion; onDownload: () => void }) {
  if (v.size_bytes === 0) return <Say icon={FileText} title="This version is empty">It has no content.</Say>;
  if (tooLarge(file, v)) {
    const limit = resolveRenderer({ contentType: v.content_type, fileName: file.name }).inlineLimit ?? 0;
    return (
      <div data-testid="version-too-large">
        <Say icon={FileText} title="Too large to show here" actions={<Button type="button" onClick={onDownload}><Download aria-hidden />Download version {v.version}</Button>}>
          This version is {formatBytes(v.size_bytes)}. Up to {formatBytes(limit)} can be shown in the preview.
        </Say>
      </div>
    );
  }
  if (rendersFromURL(v.content_type, file.name)) return <div data-testid="version-preview"><Rendered file={file} version={v} /></div>;
  return <Text file={file} version={v} />;
}

function Text({ file, version: v }: { file: StoredFile; version: FileVersion }) {
  const [mode, setMode] = useState<Mode>("page");
  const text = useVersionContent(file.id, v.version, file.kind);
  const copy = useCopyText(text.data ?? "", `version ${v.version}`, "Copy text");
  if (text.isError) {
    return (
      <Say error icon={TriangleAlert} title={`Version ${v.version} could not be loaded.`} actions={<Button type="button" onClick={() => void text.refetch()}>Try again</Button>}>
        Try again, or open another version.
      </Say>
    );
  }
  if (text.data === undefined) return <LoadingRows rows={6} />;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        {!exceedsSourceLimit(v.content_type, v.size_bytes, file.name) && <ShowAs label="View" value={mode} onChange={setMode} options={[{ value: "page", label: "Page" }, { value: "code", label: "Code" }]} />}
        {mode === "page" && copy.button}
      </div>
      {copy.refused}
      {mode === "page"
        ? <Rendered file={file} version={v} text={text.data} />
        : <div data-testid="version-source"><CodeBlock title="Code" text={text.data} /></div>}
    </>
  );
}

function Rendered({ file, version: v, text }: { file: StoredFile; version: FileVersion; text?: string }) {
  return <ContentRenderer contentType={v.content_type} content={text} fileName={file.name} contentUrl={versionContentUrl(file.id, v.version, file.kind)} sizeBytes={v.size_bytes} />;
}
