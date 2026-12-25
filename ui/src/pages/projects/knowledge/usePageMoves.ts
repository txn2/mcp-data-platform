import { arrangePages, movePage, useChangePages, usePagesRefresh, type PageArrangement, type PageList } from "@/api/portal/hooks/projectPages";
import { toastWithUndo } from "@/api/changes";
import type { Move } from "@/lib/boardMoves";

/** Putting the project's own pages in another place. */
export function useMovePage(project: string) {
  const move = useChangePages(project, ({ id, to }: Move) => movePage(project, id, { under: to.in, before: to.before ?? "" }));
  return (m: Move) => move.mutateAsync(m);
}

export const arrangementOf = (list: PageList): PageArrangement => ({ order: list.linked.map((p) => p.id), pinned: list.pinned_page_id ?? "" });

/** Putting the pages that others keep in order, for everyone in the project. */
export function useArrange(project: string, list: PageList) {
  const change = useChangePages(project, (to: PageArrangement) => arrangePages(project, to));
  const refresh = usePagesRefresh(project);
  const was = arrangementOf(list);
  return {
    save: (to: Partial<PageArrangement>) => change.mutateAsync({ ...was, ...to }),
    say: (text: string) => toastWithUndo(text, () => arrangePages(project, was), () => void refresh(), "It is as it was"),
  };
}
