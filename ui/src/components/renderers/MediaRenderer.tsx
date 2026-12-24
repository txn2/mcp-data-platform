import { useCallback, useState } from "react";
import { DownloadLink, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import { formatBytes } from "@/lib/format";

interface MediaRendererProps {
  contentUrl: string;
  contentType: string;
  fileName?: string;
  sizeBytes?: number;
}

export function AudioRenderer(props: MediaRendererProps) {
  return <MediaFrame {...props} kind="audio" />;
}

export function VideoRenderer(props: MediaRendererProps) {
  return <MediaFrame {...props} kind="video" />;
}

/**
 * A recording in the browser's own player, which has what people know: volume,
 * speed, captions, a small window. It asks for the part that is played, so a
 * long one is not fetched whole.
 */
function MediaFrame({ contentUrl, fileName, sizeBytes, kind }: MediaRendererProps & { kind: "audio" | "video" }) {
  const [failed, setFailed] = useState(false);
  // A file can fail before the page is drawn, when nobody hears its error event.
  const failedAlready = useCallback((el: HTMLMediaElement | null) => { if (el?.error) setFailed(true); }, []);
  const name = fileName || (kind === "audio" ? "Audio" : "Video");
  const player = { src: contentUrl, controls: true, preload: "metadata", "aria-label": name, onError: () => setFailed(true), ref: failedAlready } as const;
  return (
    <ViewerFrame still name={name} download={<DownloadLink url={contentUrl} name={fileName} short />} foot={sizeBytes ? <span>{formatBytes(sizeBytes)}</span> : undefined} bodyClass="grid place-items-center p-4">
      {failed ? (
        <ViewerSays error title="This browser cannot play it">The file is fine. Another browser, or a player on your computer, may open it.</ViewerSays>
      ) : kind === "audio" ? (
        <audio {...player} className="w-full max-w-160"><track kind="captions" /></audio>
      ) : (
        <video {...player} className="mx-auto w-full" style={{ maxHeight: "min(65vh, 600px)" }}><track kind="captions" /></video>
      )}
    </ViewerFrame>
  );
}
