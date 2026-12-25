import { toastWithUndo } from "@/api/changes";
import { deletePage, restorePage, usePagesRefresh } from "@/api/portal/hooks/pages";
import { quoted } from "./words";

/** Deleting, hiding and bringing back, wherever a page is shown. */
export function usePageActions() {
  const refresh = usePagesRefresh();
  const after = () => void refresh();
  return {
    remove: async (page: { id: string; title: string }, hides: boolean) => {
      await deletePage(page.id);
      await refresh();
      toastWithUndo(hides ? `${quoted(page.title)} is hidden` : `${quoted(page.title)} is in Trash`, () => restorePage(page.id), after, "It is back");
    },
    restore: async (page: { id: string; title: string }, hidden: boolean) => {
      await restorePage(page.id);
      await refresh();
      toastWithUndo(hidden ? "It is back in the list" : "It is restored, and links to it work again", () => deletePage(page.id), after);
    },
  };
}
