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
      toastWithUndo(hides ? `${quoted(page.title)} was hidden` : `${quoted(page.title)} was moved to Trash`, () => restorePage(page.id), after, "Page restored");
    },
    restore: async (page: { id: string }) => {
      await restorePage(page.id);
      await refresh();
      toastWithUndo("Page restored", () => deletePage(page.id), after);
    },
  };
}
