import { useState } from "react";
import type { Asset } from "@/api/portal/types";
import { AssetPreviewModal } from "@/components/AssetPreviewModal";
import { AssetsTabs } from "@/components/AssetsTabs";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { InfiniteFooter } from "@/components/InfiniteFooter";
import {
  DEFAULT_ASSET_SORT,
  dateColumnFor,
  toggleSort,
  type AssetSortKey,
  type ListSort,
} from "@/components/listSort";
import { getStoredViewMode, storeViewMode, type ViewMode } from "@/components/listView";
import { getStoredScope, scopePhrase, storeScope, type Scope } from "@/components/ScopeFilter";
import { useResolvedDark } from "@/stores/theme";
import { AssetFilterBar } from "./browse/AssetFilterBar";
import type { AssetStatusFilter } from "@/api/portal/hooks/assets";
import { AssetGrid } from "./browse/AssetGrid";
import { AssetsEmpty } from "./browse/AssetsEmpty";
import { TYPED_SEARCH_NOTE } from "@/lib/typedSearch";
import { AssetTable } from "./browse/AssetTable";
import { useAssetBrowse } from "./browse/useAssetBrowse";
import { useStarredParam } from "./browse/starredParam";
import { AssetBulk, rowSelection, type RowSelection } from "./browse/bulk/AssetBulk";
import { useAssetSelection } from "./browse/bulk/selection";
import { SaveAsView } from "@/pages/views/SaveAsView";
import { ListedAttributes } from "@/components/attributes/ListedAttributes";
import { useProjectListing } from "@/components/projects/ProjectListing";
import { ProjectScopedList } from "@/components/projects/ProjectScopedList";
import { RowProjectsContext } from "@/components/projects/RowProjects";

interface Props {
  onNavigate: (path: string) => void;
}

type Previewing = { id: string; name: string; contentType: string; sizeBytes: number };

export function MyAssetsPage({ onNavigate }: Props) {
  const isDark = useResolvedDark();
  const [scope, setScope] = useState<Scope>(getStoredScope);
  const [search, setSearch] = useState("");
  const [contentType, setContentType] = useState("");
  const [tag, setTag] = useState("");
  const [owners, setOwners] = useState<string[]>([]);
  const [status, setStatus] = useState<AssetStatusFilter | "">("");
  const [verified, setVerified] = useState(false);
  const [starred, setStarred] = useStarredParam();
  const [sort, setSort] = useState<ListSort<AssetSortKey>>(DEFAULT_ASSET_SORT);
  const [viewMode, setViewMode] = useState<ViewMode>(getStoredViewMode);
  const [previewing, setPreviewing] = useState<Previewing | null>(null);

  const browse = useAssetBrowse({ scope, search, contentType, tag, owners, sort, status: status || undefined, verified, starred });
  const selection = useAssetSelection();
  const projects = useProjectListing("asset", browse.displayItems.map((i) => i.asset.id));

  function changeViewMode(mode: ViewMode) {
    setViewMode(mode);
    storeViewMode(mode);
  }

  function changeScope(next: Scope) {
    setScope(next);
    storeScope(next);
  }

  function clearFilters() {
    setStarred(false);
    setSearch("");
    setContentType("");
    setTag("");
    setOwners([]);
    setStatus("");
    setVerified(false);
  }

  return (
    <div className="space-y-4">
      <AssetsTabs active="assets" onNavigate={onNavigate} />

      <AssetFilterBar
        scope={scope}
        onScopeChange={changeScope}
        search={search}
        onSearchChange={setSearch}
        contentType={contentType}
        onContentTypeChange={setContentType}
        tag={tag}
        onTagChange={setTag}
        tagFacets={browse.tagFacets}
        owners={owners}
        onOwnersChange={setOwners}
        authorFacets={browse.authorFacets}
        status={status}
        onStatusChange={setStatus}
        projects={projects}
        verified={verified}
        onVerifiedChange={setVerified}
        starred={starred}
        onStarredChange={setStarred}
        sort={sort}
        onSortChange={setSort}
        // Relevance ranking, not a column, decides the order of a search.
        sortDisabled={browse.searching}
        viewMode={viewMode}
        onViewModeChange={changeViewMode}
        resultCount={browse.total}
      />

      <div className="flex flex-wrap items-center justify-end gap-2 empty:hidden">
        <SaveAsView filters={{ scope, search, contentType, tag, owners, status, verified, sort }} onNavigate={onNavigate} />
      </div>

      <AssetBulk
        selection={selection}
        items={browse.displayItems}
        total={browse.total}
        filters={browse.filters}
        query={browse.query}
        onNavigate={onNavigate}
      />

      {projects.scoped ? (
        <ProjectScopedList kind="asset" listing={projects} noun="assets" onNavigate={onNavigate} />
      ) : (
        <ListedAttributes kind="asset" ids={browse.displayItems.map((i) => i.asset.id)} onNavigate={onNavigate}>
          <RowProjectsContext.Provider value={{ kind: "asset", tags: projects.tags, onNavigate }}>
            <Results
              browse={{ ...browse, displayItems: browse.displayItems.filter((i) => projects.keep(i.asset.id)) }}
              selection={rowSelection(selection, browse.displayItems)}
              scope={scope}
              starredEmpty={starredEmptyState(starred, [search, contentType, tag, owners.length, status, verified], clearFilters)}
              viewMode={viewMode}
              isDark={isDark}
              sort={sort}
              onSort={(key) => setSort((s) => toggleSort(s, key))}
              onNavigate={onNavigate}
              onPreview={(asset: Asset) =>
                setPreviewing({
                  id: asset.id,
                  name: asset.name,
                  contentType: asset.content_type,
                  sizeBytes: asset.size_bytes,
                })
              }
            />
          </RowProjectsContext.Provider>
        </ListedAttributes>
      )}

      {/* The filtered list is whole, and counts itself. */}
      {!projects.scoped && (
        <>
          <InfiniteFooter hasMore={browse.canLoadMore} isLoadingMore={browse.loadingMore} onLoadMore={browse.loadMore} />
          <ResultCount browse={browse} scope={scope} />
        </>
      )}

      {previewing && (
        <AssetPreviewModal
          assetId={previewing.id}
          assetName={previewing.name}
          contentType={previewing.contentType}
          sizeBytes={previewing.sizeBytes}
          onClose={() => setPreviewing(null)}
        />
      )}
    </div>
  );
}

/** What the list says when Starred finds nothing: whether another filter is on too, and how to clear them all. */
function starredEmptyState(starred: boolean, others: unknown[], onClear: () => void) {
  return starred ? { otherFilters: others.some(Boolean), onClear } : undefined;
}

type BrowseResult = ReturnType<typeof useAssetBrowse>;

/** The list itself: loading, empty for one of several reasons, or the rows. */
function Results({
  browse,
  selection,
  scope,
  starredEmpty,
  viewMode,
  isDark,
  sort,
  onSort,
  onNavigate,
  onPreview,
}: {
  browse: BrowseResult;
  selection: RowSelection;
  scope: Scope;
  /** Set while the Starred filter is on (#3073). */
  starredEmpty?: { onClear: () => void; otherFilters: boolean };
  viewMode: ViewMode;
  isDark: boolean;
  sort: ListSort<AssetSortKey>;
  onSort: (key: AssetSortKey) => void;
  onNavigate: (path: string) => void;
  onPreview: (asset: Asset) => void;
}) {
  if (browse.isLoadingList) {
    return (
      <p className="py-12 text-center text-sm text-muted-foreground">
        {browse.searching ? "Searching..." : "Loading..."}
      </p>
    );
  }

  if (browse.loadFailed) {
    return (
      <LoadFailed
        title={
          browse.searching
            ? "The search could not be run"
            : `${scope === "shared" ? "The assets shared with you" : "Your assets"} could not be loaded`
        }
        onRetry={browse.retry}
      />
    );
  }

  if (browse.displayItems.length === 0) {
    return (
      <AssetsEmpty
        scope={scope}
        searching={browse.searching}
        query={browse.query}
        tooShort={browse.tooShort}
        starred={starredEmpty}
      />
    );
  }

  return viewMode === "grid" ? (
    <AssetGrid
      items={browse.displayItems}
      shareSummaries={browse.shareSummaries}
      threadCounts={browse.threadCounts}
      isDark={isDark}
      dateKey={dateColumnFor(sort.key)}
      onNavigate={onNavigate}
      selection={selection}
    />
  ) : (
    <AssetTable
      items={browse.displayItems}
      shareSummaries={browse.shareSummaries}
      threadCounts={browse.threadCounts}
      sort={sort}
      // A relevance search is ranked, not sorted; its headers would otherwise
      // claim an ordering the rows do not have.
      onSort={browse.searching ? undefined : onSort}
      onNavigate={onNavigate}
      onPreview={onPreview}
      selection={selection}
    />
  );
}

/** How much of the list is on screen, phrased for the scope that produced it. */
function ResultCount({ browse, scope }: { browse: BrowseResult; scope: Scope }) {
  if (browse.total === undefined || browse.assets.length === 0) return null;
  if (browse.searching) {
    return (
      <p className="text-center text-xs text-muted-foreground">
        {browse.total} {browse.total === 1 ? "match" : "matches"} for &ldquo;{browse.query}&rdquo; in{" "}
        {scopePhrase(scope, "assets")}, ranked by relevance. {TYPED_SEARCH_NOTE}
      </p>
    );
  }
  if (browse.assets.length >= browse.total) return null;
  return (
    <p className="text-center text-sm text-muted-foreground">
      Showing {browse.assets.length} of {browse.total} assets
    </p>
  );
}
