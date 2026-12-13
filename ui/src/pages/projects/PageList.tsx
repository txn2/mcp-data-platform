import { useEffect, useMemo, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight, Plus } from "lucide-react";
import type { ProjectItem, ProjectPage } from "@/api/portal/hooks/projects";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ancestorsOf, pageTree, type PageNode } from "./pageTree";

const INDENT = 16;

/** matching is what has q in its title, in the order listed. */
function matching<T>(all: T[], titleOf: (t: T) => string, q: string): T[] {
  return all.filter((t) => titleOf(t).toLowerCase().includes(q));
}

/** titleIn is the title of the page being read, or nothing for one that is not in the list. */
function titleIn(pages: ProjectPage[], linked: ProjectItem[], current: string): string | undefined {
  return pages.find((p) => p.id === current)?.title ?? linked.find((it) => it.id === current)?.name;
}

/**
 * PageList is everything there is to read on a project's Knowledge tab
 * (#3048): the project's own pages, the brief first and the rest nested under
 * the page each was placed in, then the knowledge pages linked to the project
 * that the reader can open. A search narrows both by title. On a phone the
 * list folds into one button naming the page being read, so the page comes
 * first.
 */
export function PageList({
  pages,
  linked,
  current,
  loading,
  onOpen,
  onNew,
}: {
  pages: ProjectPage[];
  linked: ProjectItem[];
  /** The page being read, "" for one that is not in the list. */
  current: string;
  loading: boolean;
  onOpen: (id: string) => void;
  onNew?: () => void;
}) {
  const [query, setQuery] = useState("");
  const [unfolded, setUnfolded] = useState(false);
  const [collapsed, toggle] = useCollapsedPages(pages, current);
  const q = query.trim().toLowerCase();
  const tree = useMemo(() => pageTree(pages), [pages]);
  const own = matching(pages, (p) => p.title, q);
  const shown = matching(linked, (it) => it.name, q);
  const title = titleIn(pages, linked, current);
  const open = (id: string) => {
    setUnfolded(false);
    onOpen(id);
  };
  return (
    <div className="min-w-0">
      <Button variant="outline" className="w-full justify-between md:hidden" aria-expanded={unfolded} aria-controls="project-pages" onClick={() => setUnfolded((v) => !v)}>
        Pages{" "}
        <span className="flex min-w-0 items-center gap-1.5 font-normal text-muted-foreground">
          <span className="truncate">{title}</span>
          <ChevronDown className={`size-4 ${unfolded ? "rotate-180" : ""}`} aria-hidden />
        </span>
      </Button>
      <nav id="project-pages" aria-label="Project pages" className={`rounded-xl border bg-card p-2.5 max-md:mt-2 md:block ${unfolded ? "" : "hidden"}`}>
        <Input type="search" aria-label="Find a page" placeholder="Find a page" className="mb-1.5 h-9" value={query} onChange={(e) => setQuery(e.target.value)} />
        {q ? (
          <ul>
            {own.map((p) => (
              <Row key={p.id} id={p.id} title={p.title} current={current} onOpen={open} />
            ))}
          </ul>
        ) : (
          <Level nodes={tree} depth={0} current={current} collapsed={collapsed} onToggle={toggle} onOpen={open} />
        )}
        {loading && <p className="px-3 py-2 text-sm text-muted-foreground">Loading…</p>}
        {shown.length > 0 && (
          <section aria-labelledby="linked-pages">
            <h3 id="linked-pages" className="pb-1 pl-[26px] pt-3 text-xs font-semibold text-muted-foreground">
              Linked pages
            </h3>
            <ul>
              {shown.map((it) => (
                <Row key={it.id} id={it.id} title={it.name} current={current} onOpen={open} />
              ))}
            </ul>
          </section>
        )}
        {q && own.length + shown.length === 0 && <p className="px-3 py-2 text-sm text-muted-foreground">No page matches the search.</p>}
        {onNew && (
          <div className="mt-2 border-t pt-2">
            <Button variant="ghost" size="sm" className="w-full justify-start" onClick={onNew}>
              <Plus className="size-3.5" aria-hidden />
              New page
            </Button>
          </div>
        )}
      </nav>
    </div>
  );
}

/** useCollapsedPages is which pages have the ones under them folded away, and the toggle; the page being read is brought into view when it changes. */
function useCollapsedPages(pages: ProjectPage[], current: string): [ReadonlySet<string>, (id: string) => void] {
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const above = useMemo(() => ancestorsOf(pages, current), [pages, current]);
  useEffect(() => {
    setCollapsed((was) => (above.some((id) => was.has(id)) ? new Set([...was].filter((id) => !above.includes(id))) : was));
  }, [above]);
  const toggle = (id: string) =>
    setCollapsed((was) => {
      const next = new Set(was);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  return [collapsed, toggle];
}

/** Level is the pages under one page, or the top of the list, each with its own under it. */
function Level({
  nodes,
  depth,
  current,
  collapsed,
  onToggle,
  onOpen,
}: {
  nodes: PageNode[];
  depth: number;
  current: string;
  collapsed: ReadonlySet<string>;
  onToggle: (id: string) => void;
  onOpen: (id: string) => void;
}) {
  return (
    <ul>
      {nodes.map(({ page, children }) => {
        const under = children.length > 0 ? { open: !collapsed.has(page.id), toggle: () => onToggle(page.id) } : undefined;
        return (
          <Row key={page.id} id={page.id} title={page.title} current={current} depth={depth} under={under} onOpen={onOpen}>
            {under?.open && <Level nodes={children} depth={depth + 1} current={current} collapsed={collapsed} onToggle={onToggle} onOpen={onOpen} />}
          </Row>
        );
      })}
    </ul>
  );
}

/** Row is one page in the list: its title, and for a page with pages under it the control that shows them. */
function Row({
  id,
  title,
  current,
  depth = 0,
  under,
  onOpen,
  children,
}: {
  id: string;
  title: string;
  current: string;
  depth?: number;
  under?: { open: boolean; toggle: () => void };
  onOpen: (id: string) => void;
  children?: ReactNode;
}) {
  const on = id === current;
  const Chevron = under?.open ? ChevronDown : ChevronRight;
  return (
    <li>
      <div className="flex items-center gap-0.5" style={{ paddingLeft: depth * INDENT }}>
        {under ? (
          <button type="button" className="flex h-6 w-[18px] shrink-0 items-center justify-center rounded hover:bg-muted" aria-expanded={under.open} aria-label={`${under.open ? "Collapse" : "Open"} pages under ${title}`} onClick={under.toggle}>
            <Chevron className="size-3.5" aria-hidden />
          </button>
        ) : (
          <span className="w-[18px] shrink-0" />
        )}
        <button type="button" title={title} aria-current={on ? "page" : undefined} className={`min-w-0 flex-1 truncate rounded-md px-2 py-1.5 text-left text-sm ${on ? "bg-muted font-medium" : "hover:bg-muted/60"}`} onClick={() => onOpen(id)}>
          {title}
        </button>
      </div>
      {children}
    </li>
  );
}
