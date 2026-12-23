import { useCallback, useEffect, useId } from "react";
import { EXPANDED_PARAM } from "@/components/assetviewer/useExpandedView";
import { returnToEntry, type HistoryEntry } from "@/lib/goBack";

// A form with unsaved changes registers here, and the shell's navigate() asks
// before leaving it (#2093): a section switch, a sidebar link, any in-app
// navigation. Closing or reloading the tab is asked by the browser's own
// beforeunload prompt. Browser Back and Forward are heard after the address
// has changed, so they are asked in askOnPop below (#3552).

const dirtyForms = new Set<string>();

// DISCARD_PROMPT is the one question every unsaved-changes guard asks.
export const DISCARD_PROMPT = "Discard unsaved changes?";

// confirmLeave reports whether navigation may proceed: true when no form has
// unsaved changes, or the person agreed to discard them.
export function confirmLeave(): boolean {
  if (dirtyForms.size === 0) return true;
  if (!window.confirm(DISCARD_PROMPT)) return false;
  dirtyForms.clear();
  return true;
}

// hasUnsavedChanges reports whether any registered form is dirty.
export function hasUnsavedChanges(): boolean {
  return dirtyForms.size > 0;
}

function onBeforeUnload(e: BeforeUnloadEvent) {
  if (dirtyForms.size === 0) return;
  e.preventDefault();
}

// shown is the history entry the dirty form is on, kept so a declined Back
// can return to it.
let shown: HistoryEntry | null = null;

function noteEntry() {
  shown = { href: window.location.href, state: window.history.state };
}

// samePage reports whether two addresses show the same page: they differ at
// most in the Expand view, which opens over the page and unmounts nothing.
function samePage(a: string, b: string): boolean {
  const page = (href: string) => {
    const url = new URL(href);
    url.searchParams.delete(EXPANDED_PARAM);
    return url.href;
  };
  return page(a) === page(b);
}

/**
 * askOnPop asks before Back or Forward leaves a form with unsaved changes.
 *
 * The browser has already moved to the other entry by the time this runs, but
 * no page has been drawn for it. Staying writes the form's own entry again on
 * top of the one moved to, which after a Back is the history the reader had
 * (without its forward entries), and stops the event, so the shell never
 * leaves the form.
 */
function askOnPop(e: PopStateEvent) {
  if (dirtyForms.size === 0 || !shown) return;
  if (samePage(shown.href, window.location.href)) {
    noteEntry();
    return;
  }
  if (confirmLeave()) return;
  e.stopImmediatePropagation();
  returnToEntry(shown);
}

// Registered when the module loads, before any page's own popstate listener,
// and in the capture phase, so it always hears the event first.
window.addEventListener("popstate", askOnPop, { capture: true });

/**
 * useUnsavedChangesGuard registers the calling form while dirty is true, and
 * releases it when it is saved or the form unmounts. It returns the release,
 * for a form that leaves the page in the same step its save succeeds in.
 */
export function useUnsavedChangesGuard(dirty: boolean): () => void {
  const id = useId();
  // Every render, not only the first: the address can change under an open form.
  useEffect(() => {
    if (dirty) noteEntry();
  });
  useEffect(() => {
    if (!dirty) return;
    dirtyForms.add(id);
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => {
      dirtyForms.delete(id);
      if (dirtyForms.size === 0) window.removeEventListener("beforeunload", onBeforeUnload);
    };
  }, [dirty, id]);
  return useCallback(() => void dirtyForms.delete(id), [id]);
}
