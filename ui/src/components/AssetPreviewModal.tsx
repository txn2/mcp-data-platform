import { useState } from "react";
import { Expand, Shrink, X } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { ViewerIn } from "@/components/ui/viewer";
import { DownloadButton } from "@/components/StandaloneDownload";
import { authHeaders } from "@/api/portal/client";
import { contentUrlOf, PreviewBody } from "@/components/AssetPreviewBody";
import { fileKindName } from "@/lib/fileKindName";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";

interface Props {
  assetId: string;
  assetName: string;
  contentType: string;
  sizeBytes?: number;
  onClose: () => void;
}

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
