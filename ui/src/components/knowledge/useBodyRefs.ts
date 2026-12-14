import { useMemo } from "react";
import { useResolveRefs } from "@/api/portal/hooks";
import { awaitingRef, extractRefUrns, type ResolvedRef } from "@/lib/entityRefs";

/**
 * useBodyRefs is the names of the items a page's body refers to (#664,
 * #3048), for MarkdownRenderer's refs: the one way a body's references are
 * read, in the Knowledge section and inside a project. Until the server
 * answers, and if it does not, each reads as its kind's word, so an id is
 * never shown in a name's place.
 */
export function useBodyRefs(body: string | undefined): Map<string, ResolvedRef> {
  const urns = useMemo(() => extractRefUrns(body ?? ""), [body]);
  const { data } = useResolveRefs(urns);
  return useMemo(() => new Map(urns.map((u) => [u, data?.get(u) ?? awaitingRef(u)])), [urns, data]);
}
