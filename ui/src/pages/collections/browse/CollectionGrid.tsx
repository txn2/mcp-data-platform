import { AttributeText } from "@/components/attributes/ListedAttributes";
import { rowDate } from "@/components/listView";
import { FolderOpen } from "lucide-react";
import type { ShareSummary } from "@/api/portal/types";
import { ThumbCard } from "@/components/cards/ThumbCard";
import { useIsMobile } from "@/hooks/useIsMobile";
import { FeedbackCountBadge } from "@/components/feedback/FeedbackCountBadge";
import { ShareIndicators } from "@/components/ShareIndicators";
import { SharePermissionBadge } from "@/components/SharePermissionBadge";
import { Badge } from "@/components/ui/badge";
import { markdownToPlainText } from "@/lib/markdownText";
import { collectionMosaicSrc } from "@/lib/thumbnailSupport";
import { useResolvedDark } from "@/stores/theme";
import { dateLabelFor, type DateColumn } from "@/components/listSort";
import type { DisplayCollection } from "./types";
import { sharedLine } from "@/lib/sharedLine";

/** The Collections list as a gallery of thumbnails. */
export function CollectionGrid({
  items,
  shareSummaries,
  threadCounts,
  dateKey,
  onNavigate,
}: {
  items: DisplayCollection[];
  shareSummaries?: Record<string, ShareSummary>;
  threadCounts?: Record<string, number>;
  /** The timestamp the list is ordered by, which is the one each card shows. */
  dateKey: DateColumn;
  onNavigate: (path: string) => void;
}) {
  const compact = useIsMobile();
  return (
    // Two narrow cards to a row on a phone (#2723).
    <div className="grid grid-cols-2 gap-3 md:gap-4 lg:grid-cols-3">
      {items.map(({ collection, share }) => (
        <CollectionCard
          key={collection.id}
          collection={collection}
          share={share}
          summary={shareSummaries?.[collection.id]}
          threadCount={threadCounts?.[collection.id]}
          dateKey={dateKey}
          onNavigate={onNavigate}
          compact={compact}
        />
      ))}
    </div>
  );
}

function CollectionCard({
  collection: coll,
  share,
  summary,
  threadCount,
  dateKey,
  onNavigate,
  compact = false,
}: {
  collection: DisplayCollection["collection"];
  share?: DisplayCollection["share"];
  summary?: ShareSummary;
  threadCount?: number;
  dateKey: DateColumn;
  onNavigate: (path: string) => void;
  /** A phone's card: the mosaic, the name on two lines and the date. */
  compact?: boolean;
}) {
  const tags = coll.asset_tags ?? [];
  const isDark = useResolvedDark();
  if (compact) {
    return (
      <ThumbCard
        onClick={() => onNavigate(`/collections/${coll.id}`)}
        thumbnailSrc={collectionMosaicSrc(coll, isDark)}
        fallbackIcon={FolderOpen}
        bodyClassName="flex flex-col gap-1.5 p-2.5"
      >
        <span className="line-clamp-2 text-sm leading-snug font-medium">{coll.name}</span>
        <span className="text-xs text-muted-foreground" title={dateLabelFor(dateKey, !!share)}>
          {new Date(rowDate(share, coll[dateKey])).toLocaleDateString()}
        </span>
      </ThumbCard>
    );
  }
  return (
    <ThumbCard
      onClick={() => onNavigate(`/collections/${coll.id}`)}
      thumbnailSrc={collectionMosaicSrc(coll, isDark)}
      fallbackIcon={FolderOpen}
      overlay={
        // Share state belongs to the owner's own view; on a collection shared
        // *with* the reader the permission pill below says it instead.
        share ? undefined : (
          <ShareIndicators
            summary={summary}
            className="absolute top-2 right-2 rounded-full bg-background/80 px-1.5 py-0.5"
          />
        )
      }
    >
      <div className="mb-2 flex w-full items-center gap-2">
        <FolderOpen className="size-5 shrink-0 text-muted-foreground" />
        <span className="flex-1 truncate text-sm font-medium">{coll.name}</span>
        <FeedbackCountBadge count={threadCount} />
      </div>
      {coll.description && (
        <p className="mb-2 line-clamp-2 text-xs text-muted-foreground">
          {markdownToPlainText(coll.description)}
        </p>
      )}
      {tags.length > 0 && (
        <div className="mb-2 flex flex-wrap gap-1">
          {tags.slice(0, 4).map((t) => (
            <Badge key={t} variant="muted" className="px-1.5">
              {t}
            </Badge>
          ))}
          {tags.length > 4 && <span className="text-xs text-muted-foreground">+{tags.length - 4}</span>}
        </div>
      )}
      {share && (
        <div className="mb-2 flex items-center gap-1.5 text-xs text-muted-foreground">
          <span className="truncate">{sharedLine(share)}</span>
          <SharePermissionBadge permission={share.permission} />
        </div>
      )}
      <AttributeText id={coll.id} className="mb-2" />
      <div className="flex w-full items-center justify-between text-xs text-muted-foreground">
        {/* The card's date carries no visible label, so the title says which
            timestamp it is — the same one the list is ordered by. */}
        <span title={dateLabelFor(dateKey, !!share)}>
          {new Date(rowDate(share, coll[dateKey])).toLocaleDateString()}
        </span>
      </div>
    </ThumbCard>
  );
}
