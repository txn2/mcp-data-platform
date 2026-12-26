import { useQueries } from "@tanstack/react-query";

import { apiFetch as portalFetch } from "@/api/portal/client";
import { resourceFetch } from "@/api/resources/client";

/** Something of the reader's that a reference can name. */
export interface ReferenceExample {
  kind: string;
  /** What follows the word of the platform: "asset:4c1e7a90". */
  rest: string;
  name: string;
  path: string;
}

type Source = [kind: string, read: () => Promise<ReferenceExample | null>];

const id = encodeURIComponent;

const SOURCES: Source[] = [
  ["Asset", async () => {
    const [first] = (await portalFetch<{ data: { id: string; name: string }[] }>("/assets?limit=1")).data ?? [];
    return first ? { kind: "Asset", rest: `asset:${first.id}`, name: first.name, path: `/assets/${id(first.id)}` } : null;
  }],
  ["Resource", async () => {
    const [first] = (await resourceFetch<{ resources: { id: string; display_name: string }[] }>("?limit=1")).resources ?? [];
    return first ? { kind: "Resource", rest: `resource:${first.id}`, name: first.display_name, path: `/resources/${id(first.id)}` } : null;
  }],
  ["Knowledge page", async () => {
    const [first] = (await portalFetch<{ pages: { id: string; title: string }[] }>("/knowledge-pages?limit=1")).pages ?? [];
    return first ? { kind: "Knowledge page", rest: `knowledge_page:${first.id}`, name: first.title, path: `/knowledge/pages/${id(first.id)}` } : null;
  }],
];

/** One of each kind that the reader may open. A kind with none is left out (#3523). */
export function useReferenceExamples(): { examples: ReferenceExample[]; loading: boolean } {
  const all = useQueries({ queries: SOURCES.map(([kind, queryFn]) => ({ queryKey: ["settings", "reference-example", kind], queryFn })) });
  return { examples: all.flatMap((q) => q.data ?? []), loading: all.some((q) => q.isPending) };
}
