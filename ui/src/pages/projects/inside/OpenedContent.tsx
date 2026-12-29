import { Suspense } from "react";

import type { AssetResponse } from "@/api/portal/types";
import { contentUrlOf, PreviewBody } from "@/components/AssetPreviewBody";
import { Loading } from "@/components/ui/say";
import { ViewerIn } from "@/components/ui/viewer";
import type { Navigate } from "../words";
import { PageText } from "./PageText";
import type { Thing } from "./useOpened";

/** The text or the file that a link in the project's knowledge led to. */
export function OpenedContent({ fill, ...props }: { thing: Thing; /** It has the whole screen. */ fill: boolean; onFollow: Navigate }) {
  return <ViewerIn fill={fill}><Suspense fallback={<Loading label="Loading the content" />}><Content {...props} /></Suspense></ViewerIn>;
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
  return (
    <ViewerIn download="place" file={{ url: contentUrlOf(asset.id), name: asset.name }}>
      <PreviewBody assetId={asset.id} assetName={asset.name} contentType={asset.content_type} sizeBytes={asset.size_bytes} />
    </ViewerIn>
  );
}
