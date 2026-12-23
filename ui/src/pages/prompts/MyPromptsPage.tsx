import { useState, useEffect, useCallback, useMemo } from "react";
import { readFailed } from "@/lib/readFailed";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { ListedAttributes } from "@/components/attributes/ListedAttributes";
import { ListFilters, useProjectListing } from "@/components/projects/ProjectListing";
import { ProjectScopedList } from "@/components/projects/ProjectScopedList";
import {
  useMyPrompts,
  useSearchMyPrompts,
  useSharedPrompts,
  usePromptUsage,
  usePromptCollections,
} from "@/api/portal/hooks";
import type { Prompt, PromptCollection } from "@/api/admin/types";
import { CollectionsManagerDialog } from "./CollectionsManagerDialog";
import { PromptCreateForm } from "./PromptCreateForm";
import { PromptFacetsBar } from "./PromptFacetsBar";
import { LibraryToolbar } from "./library/LibraryToolbar";
import { PromptResults } from "./library/PromptResults";
import type { LibraryGroup, Tab } from "./library/types";
import type { UsageFacet } from "./promptUsage";
import {
  allFacets,
  facetsActive,
  matchesFacets,
  sortRows,
  type Facets,
  type Row,
  type SortDir,
  type SortKey,
} from "./promptList";
import { compareNames, sortNames } from "@/lib/sortByName";

interface Props {
  onNavigate: (path: string) => void;
}

/** tagsOf is every tag the rows carry, by name. */
const tagsOf = (rows: Row[]) => sortNames(new Set(rows.flatMap((r) => r.prompt.tags ?? [])));

/** ownersOf is everyone who owns a row, by address. */
const ownersOf = (rows: Row[]) => sortNames(new Set(rows.flatMap((r) => r.prompt.owner_email || [])));

/** emptyText is what a list with no rows says, and what to do about it. */
function emptyText(query: string, filtered: boolean, mine: boolean): { message: string; hint?: string } {
  if (query) return { message: `No prompts match "${query}"` };
  if (filtered) return { message: "No prompts match the current filters" };
  if (mine) return { message: "You don't own any prompts yet", hint: "Create a prompt, or open the Library tab for your team's approved prompts." };
  return { message: "The library is empty", hint: "Approved team prompts appear here once promoted." };
}

type Read = { isError: boolean; data?: unknown; refetch: () => Promise<unknown> };

/** The reads the list in view is made of. */
function readsInView(searching: boolean, tab: Tab, reads: Record<"search" | "mine" | "shared", Read>): Read[] {
  if (searching) return [reads.search];
  return tab === "mine" ? [reads.mine, reads.shared] : [reads.mine];
}

function PromptsLoadFailed({ searching, onRetry }: { searching: boolean; onRetry: () => void }) {
  return <LoadFailed title={searching ? "The search could not be run" : "Your prompts could not be loaded"} onRetry={onRetry} />;
}

export function MyPromptsPage({ onNavigate }: Props) {
  const [tab, setTab] = useState<Tab>("mine");
  const [search, setSearch] = useState("");
  const [debouncedSearch, setDebouncedSearch] = useState("");
  const [creating, setCreating] = useState(false);
  const [managingCollections, setManagingCollections] = useState(false);
  const [sortBy, setSortBy] = useState<SortKey>("name");
  const [sortDir, setSortDir] = useState<SortDir>("asc");
  const [facets, setFacets] = useState<Facets>(allFacets);

  useEffect(() => {
    const timer = setTimeout(() => setDebouncedSearch(search), 300);
    return () => clearTimeout(timer);
  }, [search]);

  const mine = useMyPrompts();
  const { data, isLoading } = mine;
  const shared = useSharedPrompts();
  const { data: sharedPrompts = [], isLoading: sharedLoading } = shared;
  // usageReady distinguishes "usage unknown" (query pending or failed) from
  // "absent from the map = never run": rows show a dash, never a false
  // "inactive" claim, until the rollup actually arrives.
  const { data: usageMap, isSuccess: usageReady } = usePromptUsage();
  const { data: collectionData } = usePromptCollections();
  const searching = debouncedSearch.trim().length > 0;
  const searchResults = useSearchMyPrompts(debouncedSearch);

  const collections = useMemo(() => collectionData?.data ?? [], [collectionData]);
  const collectionById = useMemo(() => {
    const m = new Map<string, PromptCollection>();
    for (const c of collections) m.set(c.id, c);
    return m;
  }, [collections]);

  // My Prompts: everything the caller owns plus shared-with-me, attributed.
  const myRows = useMemo<Row[]>(() => {
    const own = (data?.personal ?? []).map((p) => ({ prompt: p }));
    const shared = sharedPrompts.map((s) => ({ prompt: s.prompt, sharedBy: s.shared_by }));
    return [...own, ...shared];
  }, [data, sharedPrompts]);

  // Library: the approved shared prompts visible to the caller.
  const libraryRows = useMemo<Row[]>(
    () => (data?.available ?? []).map((p) => ({ prompt: p })),
    [data],
  );

  const rows = tab === "mine" ? myRows : libraryRows;
  const isMineTab = tab === "mine";

  // Facet vocabularies come from the active bucket's rows.
  const tagOptions = useMemo(() => tagsOf(rows), [rows]);
  const ownerOptions = useMemo(() => ownersOf(rows), [rows]);

  // handleSort toggles direction on the active column, or activates a new
  // column at its default direction (usage sorts default descending, most
  // active first). State updates stay outside the updater functions so
  // StrictMode's double-invocation cannot cancel the toggle.
  const handleSort = useCallback(
    (key: SortKey) => {
      if (sortBy === key) {
        setSortDir((d) => (d === "asc" ? "desc" : "asc"));
        return;
      }
      setSortBy(key);
      setSortDir(key === "name" ? "asc" : "desc");
    },
    [sortBy],
  );

  const projects = useProjectListing("prompt", rows.map((r) => r.prompt.id));
  const { keep } = projects;
  const visibleRows = useMemo(() => {
    // Without usage data the activity facet must not misclassify everything
    // as inactive, so it is suspended until the rollup arrives.
    const effective = usageReady ? facets : { ...facets, usage: "all" as UsageFacet };
    return sortRows(
      rows.filter((r) => matchesFacets(r, effective, usageMap?.[r.prompt.id]) && keep(r.prompt.id)),
      sortBy,
      sortDir,
      usageMap,
    );
  }, [rows, facets, usageMap, usageReady, sortBy, sortDir, keep]);

  // Both buckets group by collection; uncollected prompts land in the trailing
  // default group. A prompt shared from a collection the caller cannot see
  // groups as uncollected, since the group header would have no name to carry.
  const grouped = useMemo<LibraryGroup[]>(() => {
    const groups = new Map<string, Row[]>();
    for (const r of visibleRows) {
      const key = r.prompt.collection_id && collectionById.has(r.prompt.collection_id)
        ? r.prompt.collection_id
        : "";
      const list = groups.get(key) ?? [];
      list.push(r);
      groups.set(key, list);
    }
    const named = [...groups.entries()]
      .filter(([id]) => id !== "")
      .map(([id, list]) => ({ collection: collectionById.get(id), rows: list }))
      .sort((a, b) => compareNames(a.collection?.name ?? "", b.collection?.name ?? ""));
    const rest = groups.get("");
    if (rest) named.push({ collection: undefined, rows: rest });
    return named;
  }, [visibleRows, collectionById]);

  // Search mode: server-ranked results across personal and Library, plus
  // client-side matches from the shared-with-me list (which the server's
  // ranked search does not cover), so both buckets are searched.
  const searchRows = useMemo<Row[]>(() => {
    const ranked = (searchResults.data?.data ?? []).map((s) => ({ prompt: s.prompt }));
    const q = debouncedSearch.trim().toLowerCase();
    const seen = new Set(ranked.map((r) => r.prompt.id));
    const sharedMatches = sharedPrompts
      .filter((s) => !seen.has(s.prompt.id))
      .filter(
        (s) =>
          (s.prompt.display_name || s.prompt.name || "").toLowerCase().includes(q) ||
          (s.prompt.description || "").toLowerCase().includes(q),
      )
      .map((s) => ({ prompt: s.prompt, sharedBy: s.shared_by }));
    return [...ranked, ...sharedMatches];
  }, [searchResults.data, sharedPrompts, debouncedSearch]);

  const listLoading = searching ? searchResults.isLoading : isLoading || (isMineTab && sharedLoading);
  // The reads behind the list in view that failed with nothing to show (#3545).
  const failed = readsInView(searching, tab, { search: searchResults, mine, shared }).filter(readFailed);
  const filtersOn = facetsActive(facets);

  // switchTab resets the facets: their vocabularies (tags, owners) and the
  // tab-specific selects (status vs owner) belong to one bucket, so a filter
  // set on one tab must not silently narrow the other.
  function switchTab(next: Tab) {
    setTab(next);
    setFacets(allFacets);
  }

  const openPrompt = useCallback((p: Prompt) => onNavigate(`/prompts/${p.id}`), [onNavigate]);

  const tableProps = {
    sortBy,
    sortDir,
    onSort: handleSort,
    usageMap,
    usageReady,
    collectionById,
    showStatus: isMineTab,
    onOpen: openPrompt,
  };

  const empty = emptyText(searching ? debouncedSearch.trim() : "", filtersOn, isMineTab);

  return (
    <div className="space-y-4">
      <LibraryToolbar
        tab={tab}
        onTabChange={switchTab}
        mineCount={myRows.length}
        libraryCount={libraryRows.length}
        search={search}
        onSearchChange={setSearch}
        onManageCollections={() => setManagingCollections(true)}
        onCreate={isMineTab ? () => setCreating(true) : undefined}
      />

      {/* Facets (browse mode; search results keep their rank order) */}
      {!searching && (
        <PromptFacetsBar
          facets={facets}
          onChange={setFacets}
          collections={collections}
          tagOptions={tagOptions}
          ownerOptions={ownerOptions}
          isMineTab={isMineTab}
        />
      )}

      {creating && (
        <PromptCreateForm
          onCreated={(p) => { setCreating(false); if (p?.id) onNavigate(`/prompts/${p.id}`); }}
          onClose={() => setCreating(false)}
        />
      )}

      {/* Relevance hint (search mode) */}
      {searching && (
        <p className="text-xs text-muted-foreground">
          Ranked by relevance to &ldquo;{debouncedSearch.trim()}&rdquo; across your prompts and the library.
        </p>
      )}

      <div className="flex flex-wrap justify-end gap-2">
        <ListFilters kind="prompt" listing={projects} />
      </div>

      {projects.scoped ? (
        <ProjectScopedList kind="prompt" listing={projects} noun="prompts" onNavigate={onNavigate} />
      ) : failed.length > 0 ? (
        <PromptsLoadFailed searching={searching} onRetry={() => failed.forEach((q) => void q.refetch())} />
      ) : (
        <ListedAttributes kind="prompt" ids={(searching ? searchRows : grouped.flatMap((g) => g.rows)).map((r) => r.prompt.id)} onNavigate={onNavigate}>
          <PromptResults
            loading={listLoading}
            searching={searching}
            rows={searchRows}
            groups={grouped}
            emptyMessage={empty.message}
            emptyHint={empty.hint}
            tableProps={tableProps}
          />
        </ListedAttributes>
      )}

      {managingCollections && (
        <CollectionsManagerDialog onClose={() => setManagingCollections(false)} />
      )}
    </div>
  );
}
