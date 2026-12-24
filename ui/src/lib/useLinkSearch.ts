import { useResources } from "@/api/resources/hooks";
import { useSearchAssets, useSearchKnowledgePages, useSearchMyPrompts } from "@/api/portal/hooks";
import { useDebounced } from "@/lib/useDebounced";

/** Something in the portal that a text can link to. */
export interface LinkTarget {
  kind: "asset" | "knowledge_page" | "prompt" | "resource";
  id: string;
  name: string;
}

/** Offered at once: the first few answer it, or more words do. */
const MOST = 8;
const limit = { limit: MOST };

const holds = (name: string, words: string[]) => words.every((w) => name.toLowerCase().includes(w));

/** Names that hold the words come first; the server also finds things by what is in them. */
function ranked(found: LinkTarget[], typed: string): LinkTarget[] {
  const words = typed.toLowerCase().split(/\s+/).filter(Boolean);
  const named = found.filter((t) => holds(t.name, words));
  return [...named, ...found.filter((t) => !named.includes(t))].slice(0, MOST);
}

/** Looks through everything in the portal that a text can link to. */
export function useLinkSearch(typed: string) {
  const words = useDebounced(typed.trim(), 250);
  const assets = useSearchAssets(words, limit);
  const pages = useSearchKnowledgePages(words, limit);
  const prompts = useSearchMyPrompts(words, limit);
  const resources = useResources({ q: words, ...limit });
  const all = [assets, pages, prompts, resources];
  const found: LinkTarget[] = [
    ...(assets.data?.data ?? []).map(({ asset }) => ({ kind: "asset" as const, id: asset.id, name: asset.name })),
    ...(pages.data ?? []).map(({ page }) => ({ kind: "knowledge_page" as const, id: page.id, name: page.title })),
    ...(prompts.data?.data ?? []).map(({ prompt }) => ({ kind: "prompt" as const, id: prompt.id, name: prompt.display_name || prompt.name })),
    ...(resources.data?.resources ?? []).map((r) => ({ kind: "resource" as const, id: r.id, name: r.display_name || r.filename })),
  ];
  return {
    found: words ? ranked(found, words) : [],
    looking: words !== typed.trim() || all.some((q) => q.isLoading),
    failed: all.some((q) => q.isError),
    retry: () => all.filter((q) => q.isError).forEach((q) => void q.refetch()),
  };
}
