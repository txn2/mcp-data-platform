import { NoPreview, useViewerPlace, ViewerIn } from "@/components/ui/viewer";
import { fileKindName } from "@/lib/fileKindName";

interface BinaryRendererProps {
  contentType: string;
  contentUrl?: string;
  fileName?: string;
  sizeBytes?: number;
}

/** What stands in for a file no viewer can show: what it is, how large, and the download. */
export function BinaryRenderer({ contentType, contentUrl, fileName, sizeBytes }: BinaryRendererProps) {
  const { fill } = useViewerPlace();
  return (
    <div role="group" aria-label={fileName || "File"} className={fill ? undefined : "rounded-lg border bg-card"}>
      <ViewerIn file={contentUrl ? { url: contentUrl, name: fileName } : undefined}>
        <NoPreview kind={fileKindName({ contentType, fileName })} size={sizeBytes} />
      </ViewerIn>
    </div>
  );
}
