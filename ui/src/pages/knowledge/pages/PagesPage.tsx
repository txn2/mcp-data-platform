import { useMemo, useState } from "react";
import { BookOpen, FolderPlus, Pencil, Plus, Search, Trash2, Undo2, Waypoints } from "lucide-react";

import { useListViews } from "@/api/portal/hooks/listViews";
import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { usePagesList, type KnowledgePageRow, type PagesExtras } from "@/api/portal/hooks/pages";
import { AttributeTermButton } from "@/components/attributes/AttributeTermButton";
import { termColumns, termFilters, useTermAddress, type OldNames } from "@/components/attributes/termList";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { Gap } from "@/components/ui/values";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { inBase } from "@/lib/inApp";
import type { ListState } from "@/lib/list";
import { refOf } from "@/lib/refScheme";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { graphPath } from "../graph/address";
import { KnowledgeFrame, type KnowledgePageProps, type Navigate } from "../parts/KnowledgeFrame";
import { askedPath } from "../search/address";
import { editPagePath, newPagePath, NEW_PAGE, pagePath, TRASH_PATH } from "./address";
import { afterTitle } from "./headings";
import { RemovePage } from "./RemovePage";
import { useBuiltin } from "./useBuiltin";
import { authorOf, fromOf, FROM_HELP, PORTAL, saysOf, vendorHelp } from "./words";

const NOUNS = ["page", "pages"] as const;

/** How older links named the project. */
const OLD: OldNames = {
  project: (value, all) => ["project", all.get("sub") === "0" && value !== "none" ? `only:${value}` : value],
  sub: () => null,
  tag: (value) => ["tag", value],
};

type List = ReturnType<typeof usePagesList>;

const tagsText = ({ tags }: KnowledgePageRow, wanted: string[] = []) => {
  if (tags.length === 0) return "None";
  // The tag that the list is narrowed to is the one that is seen.
  const first = tags.find((t) => wanted.includes(t)) ?? tags[0];
  return tags.length > 1 ? `${first} and ${tags.length - 1} more` : first!;
};

const orGap = (text: string) => (text === "None" ? <Gap kind="none" /> : text);

function columnsOf({ nameOf }: List, { filters }: ListState): ListColumn<KnowledgePageRow>[] {
  const by = (p: KnowledgePageRow) => authorOf(p, p.updated_by && nameOf(p.updated_by));
  const feedback = (p: KnowledgePageRow) => (p.open_feedback ? sayCount(p.open_feedback) : "None");
  const tags = (p: KnowledgePageRow) => tagsText(p, filters.tag);
  return [
    { id: "from", label: "From", text: fromOf, width: 130, order: "text" },
    { id: "tags", label: "Tags", text: tags, cell: (p) => orGap(tags(p)), width: 150 },
    { id: "open_feedback", label: "Open feedback", text: feedback, cell: (p) => orGap(feedback(p)), width: 116, order: "amount" },
    { id: "changed_by", label: "Changed by", text: by, width: 130, order: "text" },
    { id: "updated", label: "Changed", text: (p) => sayWhen(new Date(p.updated_at)), width: 104, order: "time" },
  ];
}

/** What a phone shows under the name. */
const lineOf = (page: KnowledgePageRow, by = "") =>
  [page.from === "here" ? "" : fromOf(page), page.open_feedback ? `${sayCount(page.open_feedback)} open feedback` : "", sayWhen(new Date(page.updated_at)), by].filter(Boolean);

const countOf = (list: List, from: string) => list.choices("from").find((c) => c.value === from)?.count ?? 0;

/** Which of the pages are only for some people. */
function OfOneVendor({ from, list }: { from: string[]; list: List }) {
  if (from.length !== 1 || !from[0]!.startsWith("vendor:")) return null;
  const vendor = list.choices("from").find((c) => c.value === from[0])?.label;
  return vendor ? <Note>{vendorHelp(vendor)}.</Note> : null;
}

/** How many of a project's pages were written in it, and the way there. */
function OfOneProject({ filters, list, onNavigate }: { filters: ListState["filters"]; list: List; onNavigate: Navigate }) {
  const [project, ...others] = filters.project ?? [];
  const only = others.length === 0 && !filters.from?.length;
  if (!project || project === "none" || !only || list.total === 0) return null;
  const written = countOf(list, "project");
  return (
    <p className="flex flex-wrap items-center gap-x-2 text-muted-foreground">
      {plural(written, "page")} written in this project{list.total > written && `, ${sayCount(list.total - written)} added to it from the rest of Knowledge`}.
      <Button type="button" variant="link" className="px-0" onClick={() => onNavigate(`/projects/${encodeURIComponent(project.replace(/^only:/, ""))}`)}>Open the project</Button>
    </p>
  );
}

function Lost({ removed }: { removed: string[] }) {
  if (removed.length === 0) return null;
  return <Note tone="warn" title="One filter was removed">This link also asked for an attribute that no longer exists. The list is shown without it.</Note>;
}

/** Nothing fits the words: the rest of Knowledge may hold it, or somebody writes it. */
function OtherWays({ state, list, writes, onNavigate }: { state: ListState; list: List; writes: boolean; onNavigate: Navigate }) {
  const words = state.q.trim();
  if (!words || list.total > 0 || list.load) return null;
  return (
    <div className="flex flex-wrap gap-2">
      <Button type="button" variant="outline" onClick={() => onNavigate(askedPath({ words }))}><Search aria-hidden />Search all of Knowledge</Button>
      {writes && <Button type="button" variant="outline" onClick={() => onNavigate(newPagePath(words))}><Plus aria-hidden />Write a page about it</Button>}
    </div>
  );
}

const EMPTY = {
  write: "Write down what people ask again and again, such as “When does our fiscal year start?” or “When do we take something back without a receipt?”. Assistants use it too. A file that should stay as it is belongs in Resources.",
  read: "Pages that other people write appear here.",
};

const removedOf = (data?: PagesExtras) => data?.removed_filters ?? [];

/** How things work here, written by people for people and assistants (#3334). */
export function PagesPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const [state, onState] = useTermAddress(currentPath, onNavigate, OLD);
  const list = usePagesList(state);
  const groups = useFilterGroups("knowledge_page").data;
  const views = useListViews("knowledge-pages", []);
  const writes = usePortalAccess().knowledge === "write";
  const builtin = useBuiltin();
  const [adding, setAdding] = useState<KnowledgePageRow | null>(null);
  const [removing, setRemoving] = useState<KnowledgePageRow | null>(null);
  const { data } = list.query;
  const search = /\?[^#]*/.exec(currentPath)?.[0] ?? "";
  const columns = useMemo(() => [...columnsOf(list, state), ...termColumns<KnowledgePageRow>(groups, "knowledge_page")], [list, state, groups]);

  const rowOf = (page: KnowledgePageRow): ListRow => {
    const path = pagePath(page.id, search);
    const own = page.from === "here";
    return {
      id: page.id,
      name: page.title,
      href: inBase(path),
      onOpen: () => onNavigate(path),
      under: page.passage ? afterTitle(page.passage, page.title) : page.summary,
      line: lineOf(page, page.updated_by ? authorOf(page, list.nameOf(page.updated_by)) : ""),
      actions: [
        writes && own ? [{ id: "edit", label: "Edit", icon: Pencil, onSelect: () => onNavigate(editPagePath(page.id)) }] : [],
        [
          { id: "graph", label: "See how it is connected", icon: Waypoints, onSelect: () => onNavigate(graphPath(refOf("knowledge_page", page.id))) },
          { id: "project", label: "Add to a project…", icon: FolderPlus, reason: page.from === "project" ? `It is a page of “${fromOf(page)}” already` : undefined, onSelect: () => setAdding(page) },
        ],
      ],
      destructive: writes && own ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setRemoving(page) }] : [],
    };
  };

  return (
    <KnowledgeFrame tab="pages" onNavigate={onNavigate}>
      <ListPage
        {...list}
        within="tab"
        title="Pages"
        holds="The pages"
        nouns={NOUNS}
        icon={BookOpen}
        state={state}
        onState={onState}
        startSort={{ key: "updated", dir: "desc" }}
        nameLabel="Page"
        columns={columns}
        rowOf={rowOf}
        filters={[
          { id: "tag", label: "Tag", options: list.choices("tag") },
          { id: "from", label: "From", options: list.choices("from", saysOf).map((c) => ({ ...c, help: FROM_HELP[c.value] ?? vendorHelp(c.label ?? "this API") })) },
          { id: "project", label: "Project", options: list.choices("project", (v) => (v === "none" ? "In no project" : undefined)) },
          { id: "open_feedback", label: "With open feedback", kind: "only", options: list.choices("open_feedback") },
          { id: "changed_by", label: "Changed by", options: list.choices("changed_by", (v) => (v === "portal" ? PORTAL : v.startsWith("catalog:") ? "The vendor of an API" : undefined)) },
          { id: "updated", label: "Changed", kind: "days", options: [] },
          ...termFilters(state.filters, groups),
        ]}
        tools={<>
          <AttributeTermButton kind="knowledge_page" filters={state.filters} onFilters={(filters) => onState({ ...state, page: 1, filters })} nouns={NOUNS} total={list.total} />
          <Button type="button" variant="outline" onClick={() => onNavigate(graphPath())}><Waypoints aria-hidden />Graph</Button>
        </>}
        searchLabel="Search titles, text and tags"
        views={views}
        action={writes && <Button type="button" onClick={() => onNavigate(NEW_PAGE)}><Plus aria-hidden />New page</Button>}
        more={writes ? [[
          { id: "trash", label: "Trash", icon: Trash2, onSelect: () => onNavigate(TRASH_PATH) },
          { id: "builtin", label: "Bring back built-in pages", hint: "Shows hidden built-in pages again, with their current text", icon: Undo2, reason: builtin.busy ? "They are being brought back" : undefined, onSelect: builtin.restore },
        ]] : undefined}
        notes={<>
          {builtin.note(() => onState({ ...state, q: "", page: 1, filters: { from: ["builtin"] } }))}
          <Lost removed={removedOf(data)} />
          <OfOneVendor from={state.filters.from ?? []} list={list} />
          <OfOneProject filters={state.filters} list={list} onNavigate={onNavigate} />
          <OtherWays state={state} list={list} writes={writes} onNavigate={onNavigate} />
        </>}
        emptyTitle="Nobody has written a page yet"
        empty={writes ? EMPTY.write : EMPTY.read}
      />
      {adding && <AddToProjectDialog kind="knowledge_page" items={[{ id: adding.id, name: adding.title }]} onClose={() => setAdding(null)} onNavigate={onNavigate} />}
      {removing && <RemovePage page={removing} onClose={() => setRemoving(null)} />}
    </KnowledgeFrame>
  );
}
