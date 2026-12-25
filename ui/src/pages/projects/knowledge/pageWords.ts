import { BookOpen, CornerLeftUp, FileText, Image } from "lucide-react";

import { apiFetch } from "@/api/portal/client";
import type { PageRow } from "@/api/portal/hooks/projectPages";
import type { FileRow } from "@/api/portal/hooks/resourceList";
import type { PickItem, PickSource } from "@/lib/picker";
import { pathOf, under, type TreeNode } from "@/lib/treeOrder";

// What the pages of a project's knowledge say in the same words.

export const PAGE_TITLE_MAX = 200;
export const SUMMARY_MAX = 300;
export const TAGS_MAX = 20;
export const PAGE_TEXT_MAX = 1_048_576;
export const WHO_READS = "Everyone who can open this project can read it.";
export const BRIEF_FIRST = "The brief always stands first.";
/** What a new brief starts with. */
export const BRIEF_START = "**Goal.** What this project is for, and by when.\n\n**Who it is for.**\n\n**Where we are.**\n\n**Decisions.**\n";

export const short = (title: string) => (title.length > 48 ? `${title.slice(0, 46)}…` : title);

export const nodesOf = (pages: PageRow[]): TreeNode[] => pages.map((p) => ({ id: p.id, title: p.title, description: p.summary, in: p.parent_page_id ?? "" }));

/** "Opening day › The tills", or that it stands under nothing. */
export const placeWords = (nodes: TreeNode[], id: string) => pathOf(nodes, id).map((n) => short(n.title)).join(" › ") || "At the top";

/** The picker's word for no page above: a choice cannot be empty. */
export const TOP = "top";
export const asPlace = (under: string) => under || TOP;
export const fromPlace = (chosen: string | null) => (chosen === TOP || !chosen ? "" : chosen);

/** Where a page can stand. `page` is the one that is placed, which cannot stand under itself. */
export function placeSource(nodes: TreeNode[], page = ""): PickSource {
  const below = new Set([page, ...(page ? under(nodes, page).map((n) => n.id) : [])]);
  return {
    word: ["page", "pages"],
    placeholder: "Search the pages of this project",
    items: [
      { id: TOP, name: "At the top", detail: "Under no other page", icon: CornerLeftUp },
      ...nodes.map((n) => ({ id: n.id, name: n.title, detail: placeWords(nodes, n.id), icon: FileText, reason: page && below.has(n.id) ? "This page, or one under it" : undefined })),
    ],
  };
}

interface KnowledgeRow {
  id: string;
  title: string;
  summary?: string;
  project?: { id: string; name: string } | string;
}

/** "Knowledge › How we work", or the project that keeps it. */
export const keptIn = (p: Pick<PageRow, "section" | "kept_by">) => (p.kept_by ? `the project “${p.kept_by}”` : ["Knowledge", ...(p.section ?? []).map((s) => s.title)].join(" › "));

/** Pages kept anywhere, to be shown in a project too. */
export const knowledgeSource = (here: Set<string>): PickSource => ({
  word: ["page", "pages"],
  placeholder: "Search Knowledge",
  search: async (q, signal) => {
    const s = new URLSearchParams({ per_page: "30", ...(q && { q }) });
    const list = await apiFetch<{ items: KnowledgeRow[]; total: number }>(`/knowledge-pages/list?${s}`, { signal });
    return { items: list.items.map((p): PickItem => ({ id: p.id, name: p.title, detail: p.summary, icon: BookOpen, reason: here.has(p.id) ? "Here already" : undefined })), total: list.total };
  },
});

/** The library of the project itself, in the list of pictures. */
export const OWN = "This project";

/** Pictures of any library the reader opens. `detail` says which, because only its readers see the picture. */
export const pictureSource = (project: string): PickSource => ({
  word: ["picture", "pictures"],
  placeholder: "Search pictures",
  search: async (q, signal) => {
    const s = new URLSearchParams({ per_page: "30", "f.group": "pictures", ...(q && { q }) });
    const list = await apiFetch<{ items: Pick<FileRow, "id" | "name" | "filename" | "library" | "library_name">[]; total: number }>(`/resources/list?${s}`, { signal });
    return { items: list.items.map((f): PickItem => ({ id: f.id, name: f.name || f.filename, detail: f.library === `project:${project}` ? OWN : (f.library_name ?? "another library"), icon: Image })), total: list.total };
  },
});

/** The headings of a text, without what stands in code. */
export const headingsOf = (text: string) => [...text.replace(/```[\s\S]*?```/g, "").matchAll(/^#{1,3} (.+)$/gm)].map((m) => m[1]!.replace(/[*`]/g, ""));
