import { useState } from "react";
import { ZoomFrame, saySides } from "@/components/ui/viewer-zoom";
import { DownloadLink, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import type { Size } from "@/lib/fileZoom";
import { formatBytes } from "@/lib/format";

interface ImageRendererProps {
  /** URL the image is loaded from. Binary content is never embedded in the page. */
  contentUrl: string;
  fileName?: string;
  sizeBytes?: number;
  contentType: string;
}

/**
 * A picture. It stands on squares, so that a part that can be seen through is
 * told apart from a white one or a black one.
 */
export function ImageRenderer({ contentUrl, fileName, sizeBytes }: ImageRendererProps) {
  const [size, setSize] = useState<Size | null>(null);
  const [failed, setFailed] = useState(false);
  const name = fileName || "Picture";
  const download = <DownloadLink url={contentUrl} name={fileName} short />;

  if (failed) {
    return (
      <ViewerFrame name={name} download={download}>
        <ViewerSays error title="This picture could not be shown">The file may be damaged, no longer there, or not really a picture.</ViewerSays>
      </ViewerFrame>
    );
  }
  const said = [size && saySides(size), sizeBytes && formatBytes(sizeBytes)].filter(Boolean).join(" · ");
  return (
    <ZoomFrame name={name} size={size} backing="checked" download={download} foot={said && <span>{said}</span>}>
      {(shown) => (
        <img
          src={contentUrl}
          alt={fileName || "Asset image"}
          onLoad={(e) => setSize({ width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight })}
          onError={() => setFailed(true)}
          draggable={false}
          // Made much larger, its own dots are what the reader came to see.
          style={{ maxWidth: size ? "none" : "100%", imageRendering: size && Number(shown.width) >= size.width * 3 ? "pixelated" : "auto", ...shown }}
        />
      )}
    </ZoomFrame>
  );
}
