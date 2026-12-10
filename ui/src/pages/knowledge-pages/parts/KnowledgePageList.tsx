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
import { ProjectFilter, ProjectScopedList, useProjectListing } from "@/components/projects/ProjectListing";
import { useProjectKnowledge } from "@/api/portal/hooks/projects";
import type { ProjectParam } from "@/components/projects/projectParam";

export function KnowledgePageList({
  canEdit,
  onOpen,
  onCreate,
  onNavigate,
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
          <ProjectFilter kind="knowledge_page" value={projects.param} onChange={projects.setParam} />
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
        <KnowledgeInProject param={projects.param} onNavigate={onNavigate} />
      ) : cards ? (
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
      ) : (
        <KnowledgeGraphView
          tag={tag}
          query={browse.query}
          onOpenPage={onOpen}
          onNavigate={onNavigate}
        />
      )}

      {/* Browse paginates; search returns a ranked top-K with no further pages.
          Rendered outside the list conditional so it also offers "Load more"
          when a client-side tag filter empties the loaded set but more pages
          remain (InfiniteFooter renders nothing once every page is loaded). */}
      {cards && !searching && (
        <InfiniteFooter
          hasMore={browse.paging.hasMore}
          isLoadingMore={browse.paging.isLoadingMore}
          onLoadMore={browse.paging.loadMore}
        />
      )}
    </div>
  );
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

/** KnowledgeInProject is Knowledge filtered to a project: its own pages, then the pages linked to it. */
function KnowledgeInProject({ param, onNavigate = () => undefined }: { param: ProjectParam; onNavigate?: (path: string) => void }) {
  return (
    <ProjectScopedList kind="knowledge_page" param={param} noun="pages" onNavigate={onNavigate} own={<ProjectPagesList project={param.project} onNavigate={onNavigate} />} />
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
