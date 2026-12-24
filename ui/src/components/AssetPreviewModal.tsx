import { useState, useEffect } from "react";
import { Expand, Shrink, X } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { FileNotLoaded, TooLargeToShow, ViewerIn, ViewerOpening } from "@/components/ui/viewer";
import { DownloadButton } from "@/components/StandaloneDownload";
import { apiFetchRaw, authHeaders, BASE_URL } from "@/api/portal/client";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { contentLoad, readsByRange, resolveRenderer } from "@/components/renderers/registry";
import { ContentFetchError, contentErrorLabel, fetchContentText } from "@/lib/contentFetch";
import { fileKindName } from "@/lib/fileKindName";
import { formatBytes } from "@/lib/format";
import { useContentUrl } from "@/lib/useContentUrl";
import { cn } from "@/lib/utils";

interface Props {
  assetId: string;
  assetName: string;
  contentType: string;
  sizeBytes?: number;
  onClose: () => void;
}

const contentUrlOf = (assetId: string) => `${BASE_URL}/assets/${assetId}/content`;

/** A window as large as the screen. On a phone every preview is. */
const WHOLE_SCREEN = "fixed inset-0 my-0 max-h-none max-w-none rounded-none border-0";
const ON_PHONE = "max-md:fixed max-md:inset-0 max-md:my-0 max-md:max-h-none max-md:max-w-none max-md:rounded-none max-md:border-0";

/**
 * A file, read without leaving the list it is in.
 *
 * What it reads is the registry's contentLoad, the rule the asset page and the
 * admin viewer read too (#1874): an inline family under its own limit is
 * fetched as text, one past it is offered as a download without being
 * requested, and a family whose renderer loads the endpoint itself is handed
 * the endpoint.
 *
 * Callers mount this only while a preview is open, so the window is always open
 * once drawn and a close request goes straight back to them.
 */
export function AssetPreviewModal({ assetId, assetName, contentType, sizeBytes, onClose }: Props) {
  const [whole, setWhole] = useState(false);
  const Size = whole ? Shrink : Expand;
  const kind = fileKindName({ contentType, fileName: assetName });
  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent capped showCloseButton={false} className={cn("h-[calc(100dvh-2rem)] max-w-5xl", ON_PHONE, whole && cn("h-dvh", WHOLE_SCREEN))} aria-describedby={undefined}>
        <div className="flex shrink-0 items-center gap-1.5 border-b py-2.5 pr-3 pl-4">
          <div className="min-w-0 flex-1">
            <DialogTitle className="truncate text-base font-semibold" title={assetName}>{assetName}</DialogTitle>
            <div className="truncate text-xs text-muted-foreground">{[kind, sizeBytes && formatBytes(sizeBytes)].filter(Boolean).join(" · ")}</div>
          </div>
          <DownloadButton contentUrl={contentUrlOf(assetId)} name={assetName} contentType={contentType} size="sm" authHeaders={authHeaders} />
          <IconButton label={whole ? "Leave full screen" : "Full screen"} className="max-md:hidden" onClick={() => setWhole(!whole)}><Size aria-hidden /></IconButton>
          <IconButton label="Close" onClick={onClose}><X aria-hidden /></IconButton>
        </div>
        <div className="flex min-h-0 flex-1 flex-col overflow-auto">
          <ViewerIn fill download="place">
            <PreviewBody assetId={assetId} assetName={assetName} contentType={contentType} sizeBytes={sizeBytes} />
          </ViewerIn>
        </div>
      </DialogContent>
    </Dialog>
  );
}

/**
 * The text read a preview makes for a family that renders from text: nothing
 * unless `enabled`, and again on retry.
 */
function usePreviewText(assetId: string, enabled: boolean) {
  const [content, setContent] = useState<string | null>(null);
  const [error, setError] = useState<unknown>(null);
  // Bumped by retry, so the read runs again after a failure.
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    setContent(null);
    setError(null);
    fetchContentText(() => apiFetchRaw(`/assets/${assetId}/content`))
      .then((text) => {
        if (!cancelled) setContent(text);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err);
      });
    return () => { cancelled = true; };
  }, [assetId, enabled, attempt]);

  return { content, error, retry: () => setAttempt((n) => n + 1) };
}

function NotLoaded({ error, retry }: { error: unknown; retry: () => void }) {
  const gone = error instanceof ContentFetchError && error.status === 404;
  return <FileNotLoaded gone={gone} details={contentErrorLabel(error)} onRetry={retry} />;
}

const limitOf = (contentType: string, fileName: string) => resolveRenderer({ contentType, fileName }).inlineLimit ?? 0;

function PreviewBody({ assetId, assetName, contentType, sizeBytes = 0 }: Omit<Props, "onClose">) {
  const contentUrl = contentUrlOf(assetId);
  const load = contentLoad(contentType, sizeBytes, assetName);
  const text = usePreviewText(assetId, load === "fetch");
  const media = useContentUrl(contentUrl, load === "url" && !readsByRange(contentType, assetName));
  // The read that is waited for is the one this family renders from.
  const read = load === "url" ? { error: media.error, retry: media.retry, waiting: media.loading } : { ...text, waiting: text.content === null };

  if (load === "too-large") return <TooLargeToShow size={sizeBytes} limit={limitOf(contentType, assetName)} />;
  if (read.error) return <NotLoaded error={read.error} retry={read.retry} />;
  if (read.waiting) return <ViewerOpening />;
  return (
    <ContentRenderer
      contentType={contentType}
      content={text.content ?? undefined}
      fileName={assetName}
      contentUrl={media.src || contentUrl}
      sizeBytes={sizeBytes}
    />
  );
}
