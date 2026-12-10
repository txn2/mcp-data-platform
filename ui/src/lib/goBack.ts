import { useEffect, useState } from "react";

// The way back from a detail page (#1470, #2992), in one copy for the shell
// and every page with a back arrow of its own.
//
// navigate() stamps appNav on every history entry it writes, with the name
// of the page it left (fromName). A page reached in-app goes back to that
// entry, which keeps its filters, tab and scroll; a page opened cold (a
// pasted address, a second tab) has no such entry and falls back to its
// section.

interface NavState {
  appNav?: boolean;
  from?: string;
  /** The name of the page this entry was reached from: a project, a collection, or a section. */
  fromName?: string;
  /** The name of the page this entry shows, once the page knows it. */
  placeName?: string;
}

function navState(): NavState {
  return (window.history.state as NavState | null) ?? {};
}

/** cameInApp reports whether this page was reached by navigating inside the portal. */
export function cameInApp(): boolean {
  return !!navState().appNav;
}

/** goBack returns to the page the reader came from, or to fallback for a page opened cold. */
export function goBack(navigate: (path: string) => void, fallback: string): void {
  if (cameInApp()) {
    window.history.back();
    return;
  }
  navigate(fallback);
}

/** placeName is the name the current page gave itself, for the entry navigated to next. */
export function placeName(): string | undefined {
  return navState().placeName;
}

/**
 * usePlaceName records the page's own name in its history entry, so the page
 * opened from it says "Back to <name>". Called by pages named by a person:
 * a project, a collection, a site, an application.
 */
export function usePlaceName(name: string | undefined): void {
  useEffect(() => {
    if (!name) return;
    window.history.replaceState({ ...navState(), placeName: name }, "", window.location.href);
  }, [name]);
}

/**
 * useBackLabel says where the back arrow goes: the page the reader came from
 * when known, else the section a cold open falls back to.
 */
export function useBackLabel(section: string): string {
  const [label] = useState(() => {
    const s = navState();
    return s.appNav && s.fromName ? `Back to ${s.fromName}` : `Back to ${section}`;
  });
  return label;
}

/**
 * useNamedPage is both halves for a page named by a person: it records the
 * page's name for the pages opened from it, and says where its own back
 * arrow goes.
 */
export function useNamedPage(section: string, page: { name: string } | undefined): string {
  usePlaceName(page?.name);
  return useBackLabel(section);
}
