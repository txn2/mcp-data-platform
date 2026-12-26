import { lazy, Suspense } from "react";

import { useAssetContent } from "@/api/portal/hooks/assets";
import type { AssetResponse } from "@/api/portal/types";
import { PreviewBody } from "@/components/AssetPreviewBody";
import { Loading } from "@/components/ui/say";
import { FileNotLoaded, ViewerIn } from "@/components/ui/viewer";
import { useContentUrl } from "@/lib/useContentUrl";
import type { Navigate } from "../words";
import { PageText } from "./PageText";
import type { Thing } from "./useOpened";

const ContentRenderer = lazy(() => import("@/components/renderers/ContentRenderer").then((m) => ({ default: m.ContentRenderer })));

/** The text or the file that a link in the project's knowledge led to. */
export function OpenedContent({ fill, ...props }: { thing: Thing; /** It has the whole screen. */ fill: boolean; onFollow: Navigate }) {
  return <ViewerIn fill={fill}><Suspense fallback={<Loading label="Loading what is in it" />}><Content {...props} /></Suspense></ViewerIn>;
}

function Content({ thing: { page, asset, resource }, onFollow }: { thing: Thing; onFollow: Navigate }) {
  if (page) return <PageText body={page.body} vendor={Boolean(page.vendor_catalog)} onFollow={onFollow} />;
  if (asset) return <AssetFile asset={asset} />;
  return resource ? <LinkedFile file={resource} /> : null;
}

function LinkedFile({ file }: { file: NonNullable<Thing["resource"]> }) {
  const url = `/api/v1/resources/${encodeURIComponent(file.id)}/content`;
  return (
    <ViewerIn download="place" file={{ url, name: file.filename }}>
      <PreviewBody assetId={file.id} assetName={file.filename} contentType={file.mime_type} sizeBytes={file.size_bytes} url={url} />
    </ViewerIn>
  );
}

function AssetFile({ asset }: { asset: AssetResponse }) {
  const url = `/api/v1/portal/assets/${encodeURIComponent(asset.id)}/content`;
  const text = useAssetContent(asset.id, asset);
  const stored = useContentUrl(url);
  if (text.isError) return <FileNotLoaded onRetry={() => void text.refetch()} />;
  return (
    <ViewerIn download="place" file={{ url, name: asset.name }}>
      <ContentRenderer contentType={asset.content_type} content={text.data} fileName={asset.name} contentUrl={stored.src || url} sizeBytes={asset.size_bytes} />
    </ViewerIn>
  );
}
