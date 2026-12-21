import { useState } from "react";
import { authHeaders } from "@/api/portal/client";
import { useVersionContent, versionContentUrl, type FileVersion, type StoredFile } from "@/api/portal/hooks/fileVersions";
import { CopyButton } from "@/components/provenance/parts";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { exceedsInlineLimit, rendersFromURL } from "@/components/renderers/registry";
import { DownloadButton } from "@/components/StandaloneDownload";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { formatBytes } from "@/lib/format";
import { truncationLabel, truncationOf } from "@/lib/truncation";

type Mode = "preview" | "source";

// VersionViewDialog is one version of an asset (#3161) or a resource (#2439):
// its text as it renders and as it was written, or, for a file that is not
// text, its preview and a download. Nothing in it changes the file.
export function VersionViewDialog({
  file,
  version,
  onCompare,
  onClose,
}: {
  file: StoredFile;
  version: FileVersion;
  /** Opens the comparison with the current version; left out where there is none to make. */
  onCompare?: () => void;
  onClose: () => void;
}) {
  const cut = truncationOf(version.metadata);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[90dvh] flex-col sm:max-w-4xl" data-testid="version-view">
        <DialogHeader>
          <DialogTitle className="break-words">
            {file.name}, version {version.version}
          </DialogTitle>
          <DialogDescription>{[new Date(version.created_at).toLocaleString(), version.created_by, version.change_summary].filter(Boolean).join(" · ")}</DialogDescription>
        </DialogHeader>
        {cut && <p className="text-sm text-amber-800 dark:text-amber-300">{truncationLabel(cut)}</p>}
        <VersionBody file={file} version={version} />
        <DialogFooter>
          {onCompare && (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                onClose();
                onCompare();
              }}
            >
              Compare with current
            </Button>
          )}
          <Button type="button" variant="outline" onClick={onClose}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

// VersionBody is the version as this dialog can show it: too large to, a file
// that is not text, or its text.
function VersionBody({ file, version }: { file: StoredFile; version: FileVersion }) {
  if (exceedsInlineLimit(version.content_type, version.size_bytes, file.name)) return <TooLarge file={file} version={version} />;
  if (rendersFromURL(version.content_type, file.name)) return <NotText file={file} version={version} />;
  return <TextBody file={file} version={version} />;
}

function TextBody({ file, version }: { file: StoredFile; version: FileVersion }) {
  const [mode, setMode] = useState<Mode>("source");
  const text = useVersionContent(file.id, version.version, file.kind);
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <ModeToggle mode={mode} onMode={setMode} />
        {text.data !== undefined && <CopyButton text={text.data} label="Copy text" caption="Copy text" />}
      </div>
      <div className="min-h-0 flex-1 overflow-auto">
        <VersionText mode={mode} file={file} version={version} text={text.data} failed={text.isError} />
      </div>
    </>
  );
}

function ModeToggle({ mode, onMode }: { mode: Mode; onMode: (m: Mode) => void }) {
  return (
    <div role="group" aria-label="Show" className="flex overflow-hidden rounded-md border">
      {(["preview", "source"] as const).map((m) => (
        <Button key={m} type="button" size="sm" variant={mode === m ? "default" : "ghost"} aria-pressed={mode === m} className="rounded-none" onClick={() => onMode(m)}>
          {m === "preview" ? "Preview" : "Source"}
        </Button>
      ))}
    </div>
  );
}

function VersionText({ mode, file, version, text, failed }: { mode: Mode; file: StoredFile; version: FileVersion; text?: string; failed: boolean }) {
  if (failed) return <p className="text-sm text-destructive">Version {version.version} could not be read.</p>;
  if (text === undefined) return <p className="text-sm text-muted-foreground">Loading version {version.version}...</p>;
  if (mode === "source") {
    return (
      <pre className="whitespace-pre-wrap break-words rounded-md border bg-muted/20 p-3 font-mono text-xs leading-5" data-testid="version-source">
        {text}
      </pre>
    );
  }
  return (
    <ContentRenderer
      contentType={version.content_type}
      content={text}
      fileName={file.name}
      contentUrl={versionContentUrl(file.id, version.version, file.kind)}
      sizeBytes={version.size_bytes}
    />
  );
}

// NotText is a version whose bytes are not text, drawn as the file's own page
// draws them. Each viewer carries its own download.
function NotText({ file, version }: { file: StoredFile; version: FileVersion }) {
  return (
    <div className="min-h-0 flex-1 overflow-auto" data-testid="version-preview">
      <ContentRenderer
        contentType={version.content_type}
        fileName={file.name}
        contentUrl={versionContentUrl(file.id, version.version, file.kind)}
        sizeBytes={version.size_bytes}
      />
    </div>
  );
}

function TooLarge({ file, version }: { file: StoredFile; version: FileVersion }) {
  return (
    <div className="flex flex-col items-center gap-3 py-10 text-center" data-testid="version-too-large">
      <p className="text-sm text-muted-foreground">Too large to show ({formatBytes(version.size_bytes)})</p>
      <DownloadButton
        contentUrl={versionContentUrl(file.id, version.version, file.kind)}
        name={file.name}
        contentType={version.content_type}
        size="sm"
        authHeaders={authHeaders}
      />
    </div>
  );
}
