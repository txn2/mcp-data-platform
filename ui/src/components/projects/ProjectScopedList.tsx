import type { ReactNode } from "react";
import { useAttributeWork, type AttributeWorkItem } from "@/api/portal/hooks/attributes";
import { useItemsProjects, useProjectKindItems, type ProjectRef, type ProjectWorkItem } from "@/api/portal/hooks/projects";
import { AttributeCells, AttributeHeads, AttributeLine, ListedAttributes, useListedColumns } from "@/components/attributes/ListedAttributes";
import { NothingMatches } from "@/components/attributes/AttributeChips";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { compareNames } from "@/lib/sortByName";
import { inApp } from "@/lib/inApp";
import { ListFilterChips, type ListedKind, type ProjectListing } from "./ProjectListing";
import { ProjectTags } from "./ProjectTags";

interface Row {
  id: string;
  kind: ListedKind;
  name: string;
  path?: string;
  facts: Record<string, unknown>;
  refs: ProjectRef[] | undefined;
}

const fromProject = (kind: ListedKind, it: ProjectWorkItem): Row => ({ ...it, kind, refs: [{ id: it.project, name: it.project_name }] });

/** useScopedRows is the items left by both filters, by name. */
function useScopedRows(kind: ListedKind, listing: ProjectListing): { rows: Row[]; found: AttributeWorkItem[]; loading: boolean; error: Error | null } {
  const { param, terms } = listing;
  const links = useProjectKindItems(param.project, kind, param.sub);
  const linked = links.data ?? NO_ITEMS;
  const work = useAttributeWork(terms);
  const found = work.data?.items[kind] ?? NO_WORK;
  const tags = useItemsProjects(kind, found.map((it) => it.id)).data;
  if (terms.length === 0) return { rows: byName(linked.map((it) => fromProject(kind, it))), found, loading: links.isLoading, error: links.error };
  const stays = staying(param.project, new Set(linked.map((it) => it.id)), tags);
  return {
    rows: byName(found.filter((it) => stays(it.id)).map((it) => ({ ...it, kind, refs: tags?.[it.id] }))),
    found,
    loading: [work.isLoading, links.isLoading, param.project === "none" && found.length > 0 && !tags].some(Boolean),
    error: listing.refused ? null : (work.error ?? links.error), // A refused filter is said beside the chips.
  };
}

const NO_ITEMS: ProjectWorkItem[] = [];
const NO_WORK: AttributeWorkItem[] = [];
const byName = (rows: Row[]) => [...rows].sort((a, b) => compareNames(a.name, b.name));

/** staying tells the items the Project filter leaves: every one, the ones in no project, or the chosen project's. */
function staying(project: string, inProject: Set<string>, tags: Record<string, ProjectRef[]> | undefined): (id: string) => boolean {
  if (!project) return () => true;
  if (project === "none") return (id) => tags?.[id]?.length === 0;
  return (id) => inProject.has(id);
}

/** useBothRows is the rows of the page's kind, after those of a second kind the page lists beside it. */
function useBothRows(kind: ListedKind, also: ListedKind | undefined, listing: ProjectListing) {
  const first = useScopedRows(kind, listing);
  const second = useScopedRows(also ?? kind, listing);
  return {
    rows: also ? [...second.rows, ...first.rows] : first.rows,
    ids: first.rows.map((r) => r.id),
    also: also && { kind: also, ids: second.rows.map((r) => r.id) },
    reasons: Object.fromEntries([...first.found, ...second.found].map((it) => [it.id, it.reasons])),
    loading: first.loading || second.loading,
    error: first.error ?? second.error,
  };
}

// ProjectScopedList is a list page filtered to a project (#2990), by
// attributes (#3157), or by both: the items of the page's kind that the
// reader can open, each with the attributes the list shows and the projects
// it is in. An item listed through its project's value says which project.
export function ProjectScopedList({
  kind,
  listing,
  noun,
  one,
  onNavigate,
  own,
  also,
}: {
  kind: ListedKind;
  /** A second kind the page lists beside the first: folders beside files. */
  also?: ListedKind;
  listing: ProjectListing;
  /** The kind as it is counted: "sites". */
  noun: string;
  /** One of them, where that is not the count without its s. */
  one?: string;
  onNavigate: (path: string) => void;
  /** What the project holds of its own of this kind, listed first: its pages, its Resources folder. */
  own?: ReactNode;
}) {
  const { rows, loading, error, ...both } = useBothRows(kind, also, listing);
  const filtered = listing.terms.length > 0;
  if (listing.refused) return <ListFilterChips kind={kind} listing={listing} nouns={noun} />;
  return (
    <div className="space-y-3">
      <ListFilterChips kind={kind} listing={listing} nouns={noun} />
      {!filtered && own}
      {error && <p className="text-sm text-destructive">{error.message}</p>}
      {!["", "none"].includes(listing.param.project) && <LinkedLine count={rows.length} listing={listing} noun={noun} onNavigate={onNavigate} />}
      {filtered && !loading && rows.length === 0 ? (
        <NothingMatches noun={one ?? noun.replace(/s$/, "")} onClear={() => listing.setTerms([])} />
      ) : (
        <ListedAttributes
          kind={kind}
          ids={both.ids}
          also={both.also}
          terms={listing.terms}
          reasons={both.reasons}
          onNavigate={onNavigate}
        >
          <Rows rows={rows} empty={loading ? "Loading…" : `No ${noun} you can open are in ${listing.name}.`} onNavigate={onNavigate} />
        </ListedAttributes>
      )}
    </div>
  );
}

/** LinkedLine names the project the list is filtered to and opens it. */
function LinkedLine({ count, listing, noun, onNavigate }: { count: number; listing: ProjectListing; noun: string; onNavigate: (path: string) => void }) {
  return (
    <p className="text-sm text-muted-foreground">
      {count} {noun} linked to{" "}
      <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(listing.param.project)}`)}>
        {listing.name}
      </button>
      {listing.param.sub ? " and its sub-projects" : ""}.
    </p>
  );
}

/** day is when an item last changed, "" when its kind does not say. */
function day(v: unknown): string {
  const d = typeof v === "string" && v ? new Date(v) : undefined;
  return d && !Number.isNaN(d.getTime()) ? d.toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" }) : "";
}

const COLUMNS = 4;

function Rows({ rows, empty, onNavigate }: { rows: Row[]; empty: string; onNavigate: (path: string) => void }) {
  const phone = useIsMobile();
  const columns = useListedColumns();
  if (phone) return <Cards rows={rows} empty={empty} onNavigate={onNavigate} />;
  return (
    <div className="overflow-hidden rounded-xl border bg-card">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <AttributeHeads />
            <TableHead>Project</TableHead>
            <TableHead>Owner</TableHead>
            <TableHead>Updated</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((it) => (
            <TableRow key={it.id}>
              <TableCell className="whitespace-normal">
                <Name row={it} onNavigate={onNavigate} />
              </TableCell>
              <AttributeCells id={it.id} />
              <TableCell>
                <ProjectTags refs={it.refs} onNavigate={onNavigate} />
              </TableCell>
              <TableCell>{String(it.facts.owner ?? "") || "—"}</TableCell>
              <TableCell>{day(it.facts.updated_at) || "—"}</TableCell>
            </TableRow>
          ))}
          {rows.length === 0 && (
            <TableRow>
              <TableCell colSpan={COLUMNS + columns.length} className="py-6 text-center text-sm text-muted-foreground">
                {empty}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </div>
  );
}

function Name({ row, onNavigate }: { row: Row; onNavigate: (path: string) => void }) {
  const about = typeof row.facts.description === "string" ? row.facts.description : "";
  return (
    <>
      {row.path ? (
        <button type="button" className="text-left font-medium hover:underline" onClick={() => onNavigate(inApp(row.path))}>
          {row.name}
        </button>
      ) : (
        <span className="font-medium">{row.name}</span>
      )}
      {row.kind === "resource_folder" && <div className="text-xs text-muted-foreground">Folder</div>}
      {about && <div className="line-clamp-1 text-xs text-muted-foreground">{about}</div>}
    </>
  );
}

/** Cards is the same rows on a phone. */
function Cards({ rows, empty, onNavigate }: { rows: Row[]; empty: string; onNavigate: (path: string) => void }) {
  if (rows.length === 0) return <p className="py-6 text-center text-sm text-muted-foreground">{empty}</p>;
  return (
    <ul className="space-y-2.5">
      {rows.map((it) => (
        <li key={it.id} className="space-y-1 rounded-xl border bg-card p-3.5 text-sm">
          <Name row={it} onNavigate={onNavigate} />
          <AttributeLine id={it.id} className="text-sm" />
          <ProjectTags refs={it.refs} onNavigate={onNavigate} />
        </li>
      ))}
    </ul>
  );
}
