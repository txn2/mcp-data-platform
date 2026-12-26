import { Download, ExternalLink, Eye, Link } from "lucide-react";

import type { PlacedAsset } from "@/api/portal/hooks/collectionList";
import { ActionMenu } from "@/components/ui/action-menu";
import { IconButton } from "@/components/ui/button";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { markdownToPlainText } from "@/lib/markdownText";
import { openHere } from "@/components/ui/list-name";
import { cn } from "@/lib/utils";
import { AssetThumb } from "../parts/AssetThumb";
import { kindWord, Signs, statusWord } from "../parts/words";
import type { PictureSize } from "./sizes";

export interface CardActs {
  /** The address of an asset inside this collection. */
  hrefOf: (id: string) => string;
  onOpen: (id: string) => void;
  onLook: (item: PlacedAsset) => void;
  onDownload: (item: PlacedAsset) => void;
}

/** One asset of a collection, at its place. */
export function AssetCard({ item, size, acts }: { item: PlacedAsset; size: PictureSize; acts: CardActs }) {
  const { asset } = item;
  if (!asset) {
    return (
      <li className="grid content-center rounded-lg border bg-card px-3 py-3">
        <p className="font-semibold">Asset not available</p>
        <p className="text-muted-foreground">It was deleted, or it is not shared with you.</p>
      </li>
    );
  }
  const href = inBase(acts.hrefOf(asset.id));
  const about = markdownToPlainText(asset.description ?? "");
  const word = asset.status && asset.status.value !== "published" ? ` · ${statusWord(asset.status.value)}` : "";
  return (
    <li className="group/card relative flex min-w-0 flex-col overflow-hidden rounded-lg border bg-card hover:border-input">
      {size !== "none" && <AssetThumb asset={asset} className={cn("aspect-16/9 border-b", size === "small" && "[&>svg]:size-6")} />}
      <div className="flex min-w-0 flex-1 items-start gap-0.5 py-1.5 pr-1 pl-3">
        <div className="min-w-0 flex-1 py-1">
          <span className="flex items-center gap-1">
            {/* The whole card leads to the asset; the buttons lie above it. */}
            <a href={href} onClick={openHere(() => acts.onOpen(asset.id))} className="line-clamp-2 min-w-0 rounded-sm font-semibold wrap-anywhere outline-none after:absolute after:inset-0 after:rounded-lg hover:underline focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-ring focus-visible:after:outline-solid">{asset.name}</a>
            <Signs asset={asset} />
          </span>
          <p className="text-muted-foreground">{kindWord(asset.kind_label)}{word}</p>
          {about && size !== "small" && <p className="mt-1 line-clamp-2 text-muted-foreground wrap-anywhere">{about}</p>}
        </div>
        <div className="relative flex">
          <IconButton label={`Preview ${asset.name}`} onClick={() => acts.onLook(item)}><Eye aria-hidden /></IconButton>
          <ActionMenu
            label={`Actions for ${asset.name}`}
            heading={asset.name}
            groups={[[
              { id: "look", label: "Preview", icon: Eye, onSelect: () => acts.onLook(item) },
              { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(href, "_blank", "noopener") },
              { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(href) },
              { id: "download", label: "Download", icon: Download, onSelect: () => acts.onDownload(item) },
            ]]}
          />
        </div>
      </div>
    </li>
  );
}
