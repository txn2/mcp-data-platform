import type { ProjectPage } from "@/api/portal/hooks/projects";

/** PageNode is a page of the project with the pages placed under it. */
export interface PageNode {
  page: ProjectPage;
  children: PageNode[];
}

/**
 * pageTree nests a project's pages under their parents, in the order the
 * server lists them (the brief first, then by title). A page whose parent is
 * not in the list, or that sits under itself, stands at the top level, so
 * every page is listed once.
 */
export function pageTree(pages: ProjectPage[]): PageNode[] {
  const under = new Map<string, ProjectPage[]>();
  const ids = new Set(pages.map((p) => p.id));
  const parentOf = (p: ProjectPage) => (p.parent_page_id && ids.has(p.parent_page_id) ? p.parent_page_id : "");
  for (const p of pages) under.set(parentOf(p), [...(under.get(parentOf(p)) ?? []), p]);
  const placed = new Set<string>();
  const nodeOf = (page: ProjectPage): PageNode => {
    placed.add(page.id);
    return { page, children: (under.get(page.id) ?? []).filter((c) => !placed.has(c.id)).map(nodeOf) };
  };
  const roots = (under.get("") ?? []).map(nodeOf);
  for (const p of pages) if (!placed.has(p.id)) roots.push(nodeOf(p));
  return roots;
}

/** flatPages is the tree's pages in reading order, each with how deep it sits. */
export function flatPages(nodes: PageNode[], depth = 0): { page: ProjectPage; depth: number }[] {
  return nodes.flatMap((n) => [{ page: n.page, depth }, ...flatPages(n.children, depth + 1)]);
}

/** ancestorsOf is the pages a page sits under, nearest first. */
export function ancestorsOf(pages: ProjectPage[], id: string): string[] {
  const byID = new Map(pages.map((p) => [p.id, p]));
  const out: string[] = [];
  let at = byID.get(id)?.parent_page_id;
  while (at && byID.has(at) && !out.includes(at) && at !== id) {
    out.push(at);
    at = byID.get(at)?.parent_page_id;
  }
  return out;
}
