import { useCallback, useEffect, useId, useSyncExternalStore } from "react";
import { EXPANDED_PARAM } from "@/components/assetviewer/useExpandedView";
import { returnToEntry, type HistoryEntry } from "@/lib/goBack";

// A form with unsaved changes registers here, and the shell's navigate() asks
// before leaving it (#2093): a section switch, a link, any in-app navigation.
// Closing or reloading the tab is asked by the browser's own beforeunload
// prompt. Browser Back and Forward are heard after the address has changed, so
// they are asked in askOnPop below (#3552). The question itself is the shell's
// (LeaveQuestion, #3290).

const dirtyForms = new Set<string>();

// asked is what happens if the person leaves, while the question is open.
let asked: (() => void) | null = null;
const listeners = new Set<() => void>();

function ask(next: (() => void) | null) {
  asked = next;
  for (const l of listeners) l();
}

/** askToLeave goes at once when nothing would be lost, and otherwise when the person agreed to lose it. */
export function askToLeave(go: () => void): void {
  if (dirtyForms.size === 0) go();
  else ask(go);
}

/** useLeaveQuestion is the open question, for the one place that draws it. */
export function useLeaveQuestion() {
  const open = useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => asked !== null,
  );
  const answer = useCallback((leave: boolean) => {
    const go = asked;
    if (leave) dirtyForms.clear();
    ask(null);
    if (leave) go?.();
  }, []);
  return { open, answer };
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
 * no page has been drawn for it. The form's own entry is written again on top
 * of the one moved to, which after a Back is the history the reader had
 * (without its forward entries), and the event stops, so the shell stays on
 * the form. Someone who then chooses to leave goes back to the entry below.
 */
function askOnPop(e: PopStateEvent) {
  if (dirtyForms.size === 0 || !shown) return;
  if (samePage(shown.href, window.location.href)) {
    noteEntry();
    return;
  }
  e.stopImmediatePropagation();
  returnToEntry(shown);
  ask(() => window.history.back());
}

// Registered when the module loads, before any page's own popstate listener,
// and in the capture phase, so it always hears the event first.
// The gallery's list is also read outside a browser, by its test.
if (typeof window !== "undefined") window.addEventListener("popstate", askOnPop, { capture: true });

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
