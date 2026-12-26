import { changedSince, toastWithUndo } from "@/api/changes";
import { changeItem, opposite, putBack, putNewestBack, useCatalogRefresh, writePart, type ItemChange } from "@/api/portal/hooks/catalogTables";
import type { AspectName } from "@/api/portal/catalog";
import { toast } from "@/lib/toast";
import { messageOf } from "./sending";

const FORBIDDEN = 403;
export const NOT_ALLOWED = "The change was not saved. You no longer have permission to edit the catalog.";

/** Why a change that has no form of its own did not work. */
export const sayRefused = (error: unknown, what: string) => ((error as { status?: number }).status === FORBIDDEN ? NOT_ALLOWED : `${what}. ${messageOf(error)}`);

/** In a form: somebody else changed the same thing while it was open. */
export const sayMeanwhile = (error: unknown) => {
  if ((error as { status?: number }).status === FORBIDDEN) return "You no longer have permission to edit the catalog.";
  return changedSince(error) ? "Someone else changed this in the meantime. Close this window to see the latest version, then try again." : messageOf(error);
};

/** The changes of the catalog that say so in one line, each with its way back. */
export function useCatalogWriting() {
  const refresh = useCatalogRefresh();
  const said = (text: string, back: () => Promise<unknown>) => {
    void refresh();
    toastWithUndo(text, back, () => void refresh());
  };
  /** Adds, changes or takes off one entry. Throws when it did not work. */
  const change = async (item: ItemChange, text: string) => {
    await changeItem(item);
    said(text, () => changeItem(opposite(item)));
  };
  /** Writes a whole part, such as all tags. Throws when it did not work. */
  const write = async (reference: string, aspect: AspectName, value: unknown, version: string, text: string) => {
    const { id } = await writePart(reference, aspect, value, version);
    said(text, () => putBack(reference, id));
  };
  return {
    refresh,
    said,
    change,
    write,
    /** Takes one entry off from a button in the page: what went wrong is said in the message. */
    takeOff: (item: Omit<ItemChange, "action">, text: string, failed = "The change could not be saved") => change({ ...item, action: "remove" }, text).catch((e: unknown) => toast({ text: sayRefused(e, failed) })),
    /** The same for a part that holds one thing. */
    clear: (reference: string, aspect: AspectName, version: string, text: string) => write(reference, aspect, null, version, text).catch((e: unknown) => toast({ text: sayRefused(e, "The change could not be saved") })),
    /** Takes back one entry of the history, and can take that back too. */
    restore: async (reference: string, id: string, text: string) => {
      try {
        await putBack(reference, id);
        said(text, () => putNewestBack(reference));
      } catch (e) {
        toast({ text: sayRefused(e, "The change could not be undone") });
      }
    },
  };
}

export type CatalogWriting = ReturnType<typeof useCatalogWriting>;
