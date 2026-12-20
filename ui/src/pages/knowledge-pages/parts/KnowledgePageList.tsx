import { ArchiveRestore, Plus } from "lucide-react";
import { useRestoreBuiltinPages } from "@/api/portal/hooks";
import { InfiniteFooter } from "@/components/InfiniteFooter";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { KnowledgeGraphView } from "../graph/KnowledgeGraphView";
import { visibleFacetTags } from "../tagFacet";
import { PageResults, TagFacet } from "./listSections";
import { useKnowledgePageBrowse } from "./useKnowledgePageBrowse";
import { ViewToggle } from "./ViewToggle";
import { ListedAttributes } from "@/components/attributes/ListedAttributes";
import { ListFilters, useProjectListing, type ProjectListing } from "@/components/projects/ProjectListing";
import { ProjectScopedList } from "@/components/projects/ProjectScopedList";
import { useProjectKnowledge } from "@/api/portal/hooks/projects";

const STAY = () => undefined;

export function KnowledgePageList({
  canEdit,
  onOpen,
  onCreate,
  onNavigate = STAY,
}: {
  canEdit: boolean;
  onOpen: (id: string) => void;
  onCreate: () => void;
  // Navigate to an in-app path, for graph nodes that are not knowledge pages.
  onNavigate?: (path: string) => void;
}) {
  const browse = useKnowledgePageBrowse();
  const projects = useProjectListing("knowledge_page", []);
  const { cards, searching, tag } = browse;
  const restore = useRestoreBuiltinPages();

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <CorpusCount total={browse.total} tag={searching ? "" : tag} />
        <div className="flex flex-wrap items-center gap-2">
          <ListFilters kind="knowledge_page" listing={projects} />
          <ViewToggle value={browse.view} onChange={browse.setView} />
          {canEdit && (
            <>
              {/* The way back from hiding a built-in page (#1390). Idempotent:
                  with nothing hidden it reports so instead of doing nothing. */}
              <Button
                variant="outline"
                size="sm"
                onClick={() => restore.mutate()}
                disabled={restore.isPending}
                title="Bring back any hidden built-in platform documentation pages, refreshed to this release."
              >
                <ArchiveRestore /> Restore built-in
              </Button>
              <Button size="sm" onClick={onCreate}>
                <Plus /> New page
              </Button>
            </>
          )}
        </div>
      </div>

      <RestoreOutcome restore={restore} />

      <SearchInput
        value={browse.query}
        onChange={(e) => browse.setQuery(e.target.value)}
        placeholder={cards ? "Search knowledge by content..." : "Find nodes in the graph..."}
      />

      {/* The cards view replaces browse with ranked results while searching, so
          the facet is hidden there; the graph keeps it, because there the query
          focuses nodes inside the tag-filtered corpus rather than replacing it
          (`searching` is false in the graph for that reason). */}
      {!searching && browse.tagCounts.length > 0 && (
        <TagFacet
          tagCounts={browse.tagCounts}
          visibleTags={visibleFacetTags(browse.tagCounts, tag, browse.tagsExpanded)}
          tag={tag}
          onSelect={browse.setTag}
          expanded={browse.tagsExpanded}
          onToggleExpanded={browse.toggleTagsExpanded}
        />
      )}

      {projects.scoped ? (
        <KnowledgeInProject listing={projects} onNavigate={onNavigate} />
      ) : cards ? (
        <ListedAttributes kind="knowledge_page" ids={browse.pages.map((p) => p.id)} onNavigate={onNavigate}>
          <PageResults
            isError={browse.isError}
            loading={browse.loading}
            pages={browse.pages}
            searching={searching}
            tag={tag}
            canEdit={canEdit}
            threadCounts={browse.threadCounts}
            onOpen={onOpen}
            onCreate={onCreate}
          />
        </ListedAttributes>
      ) : (
        <KnowledgeGraphView
          tag={tag}
          query={browse.query}
          onOpenPage={onOpen}
          onNavigate={onNavigate}
        />
      )}

      <MorePages browse={browse} />
    </div>
  );
}

/**
 * MorePages offers the rest of a browse; search returns a ranked top-K with no
 * further pages. It stands outside the list so it also offers "Load more" when
 * a client-side tag filter empties the loaded set but more pages remain
 * (InfiniteFooter renders nothing once every page is loaded).
 */
function MorePages({ browse }: { browse: ReturnType<typeof useKnowledgePageBrowse> }) {
  if (!browse.cards || browse.searching) return null;
  return <InfiniteFooter hasMore={browse.paging.hasMore} isLoadingMore={browse.paging.isLoadingMore} onLoadMore={browse.paging.loadMore} />;
}

/** CorpusCount states how much of the knowledgebase this listing covers. */
/**
 * RestoreOutcome reports what the last Restore built-in did (#1390): the count
 * that came back, or that nothing was hidden, or that the call failed.
 */
function RestoreOutcome({ restore }: { restore: ReturnType<typeof useRestoreBuiltinPages> }) {
  if (restore.isError) {
    return <p className="text-xs text-destructive">Restoring built-in pages failed.</p>;
  }
  if (!restore.isSuccess) return null;
  const n = restore.data.restored;
  return (
    <p className="text-xs text-muted-foreground">
      {n > 0
        ? `Restored ${n} built-in ${n === 1 ? "page" : "pages"}.`
        : "No hidden built-in pages to restore."}
    </p>
  );
}

function CorpusCount({ total, tag }: { total: number; tag: string }) {
  return (
    <p className="text-sm text-muted-foreground">
      <span className="font-semibold text-foreground">{total}</span>{" "}
      {total === 1 ? "knowledge page" : "knowledge pages"}
      {tag && (
        <>
          {" "}
          tagged <span className="font-medium text-foreground">{tag}</span>
        </>
      )}
    </p>
  );
}

/** KnowledgeInProject is Knowledge filtered to a project, its own pages and then the pages linked to it, or by attributes. */
function KnowledgeInProject({ listing, onNavigate }: { listing: ProjectListing; onNavigate: (path: string) => void }) {
  return (
    <ProjectScopedList kind="knowledge_page" listing={listing} noun="pages" onNavigate={onNavigate} own={<ProjectPagesList project={listing.param.project} onNavigate={onNavigate} />} />
  );
}

/** ProjectPagesList is a project's own pages, for Knowledge filtered to the project (#2990). */
function ProjectPagesList({ project, onNavigate }: { project: string; onNavigate?: (path: string) => void }) {
  const pages = useProjectKnowledge(project).data?.pages ?? [];
  if (pages.length === 0) return null;
  return (
    <section aria-label="The project's pages" className="space-y-1">
      <h3 className="text-sm font-semibold">The project&apos;s pages</h3>
      <ul className="divide-y rounded-xl border bg-card">
        {pages.map((p) => (
          <li key={p.id}>
            <button
              type="button"
              className="block w-full px-4 py-2 text-left text-sm hover:bg-muted/50"
              onClick={() => onNavigate?.(`/projects/${encodeURIComponent(project)}/knowledge/${encodeURIComponent(p.id)}`)}
            >
              {p.title}
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
