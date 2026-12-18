import { useState } from "react";
import { BASE_URL, authHeaders } from "@/api/portal/client";
import { useVersionContent } from "@/api/portal/hooks/assets";
import type { AssetVersion } from "@/api/portal/types";
import { CopyButton } from "@/components/provenance/parts";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { exceedsInlineLimit } from "@/components/renderers/registry";
import { DownloadButton } from "@/components/StandaloneDownload";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { formatBytes } from "@/lib/format";
import { truncationLabel, truncationOf } from "@/lib/truncation";

type Mode = "preview" | "source";

// VersionViewDialog is one version of an asset (#3161): its text as it renders
// and as it was written. Nothing in it changes the asset.
export function VersionViewDialog({
  assetId,
  assetName,
  version,
  onCompare,
  onClose,
}: {
  assetId: string;
  assetName: string;
  version: AssetVersion;
  /** Opens the comparison with the current version; left out where there is none to make. */
  onCompare?: () => void;
  onClose: () => void;
}) {
  const [mode, setMode] = useState<Mode>("source");
  const tooLarge = exceedsInlineLimit(version.content_type, version.size_bytes, assetName);
  const text = useVersionContent(tooLarge ? "" : assetId, version.version);
  const cut = truncationOf(version.metadata);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[90dvh] flex-col sm:max-w-4xl" data-testid="version-view">
        <DialogHeader>
          <DialogTitle className="break-words">
            {assetName}, version {version.version}
          </DialogTitle>
          <DialogDescription>{[new Date(version.created_at).toLocaleString(), version.created_by, version.change_summary].filter(Boolean).join(" · ")}</DialogDescription>
        </DialogHeader>
        {cut && <p className="text-sm text-amber-800 dark:text-amber-300">{truncationLabel(cut)}</p>}
        {tooLarge ? (
          <TooLarge assetId={assetId} assetName={assetName} version={version} />
        ) : (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <ModeToggle mode={mode} onMode={setMode} />
              {text.data !== undefined && <CopyButton text={text.data} label="Copy text" caption="Copy text" />}
            </div>
            <div className="min-h-0 flex-1 overflow-auto">
              <VersionText mode={mode} assetId={assetId} assetName={assetName} version={version} text={text.data} failed={text.isError} />
            </div>
          </>
        )}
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

/** Where a version's bytes are read. */
const contentPath = (assetId: string, version: number) => `${BASE_URL}/assets/${encodeURIComponent(assetId)}/versions/${version}/content`;

function VersionText({ mode, assetId, assetName, version, text, failed }: { mode: Mode; assetId: string; assetName: string; version: AssetVersion; text?: string; failed: boolean }) {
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
    <ContentRenderer contentType={version.content_type} content={text} fileName={assetName} contentUrl={contentPath(assetId, version.version)} sizeBytes={version.size_bytes} />
  );
}

function TooLarge({ assetId, assetName, version }: { assetId: string; assetName: string; version: AssetVersion }) {
  return (
    <div className="flex flex-col items-center gap-3 py-10 text-center" data-testid="version-too-large">
      <p className="text-sm text-muted-foreground">Too large to show ({formatBytes(version.size_bytes)})</p>
      <DownloadButton contentUrl={contentPath(assetId, version.version)} name={assetName} contentType={version.content_type} size="sm" authHeaders={authHeaders} />
    </div>
  );
}
