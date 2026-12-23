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

/**
 * fromTab reports whether the event being handled came from a tab: a
 * role="tab" control, which every Tabs trigger is (#3000). A tab's address
 * change is read from the event, in this one place, so every tabbed page
 * keeps Back working with no page doing anything for it.
 */
export function fromTab(ev: Event | undefined = window.event): boolean {
  const target = ev?.target;
  return target instanceof Element && target.closest('[role="tab"]') !== null;
}

/** visitKind is how a navigation is recorded: a replace, a tab switch, or a new entry. */
export function visitKind(replace?: boolean): "push" | "replace" | "tab" {
  if (replace) return "replace";
  return fromTab() ? "tab" : "push";
}

/**
 * recordVisit writes the history entry for an in-app navigation to target,
 * leaving the page at from.
 *
 * A tab switch rewrites the current entry and keeps all of it (where the
 * visit was reached from, its name and the page's own name), so one Back,
 * the browser's or the page's arrow, leaves the page rather than stepping
 * through its tabs (#3000). A replace (a canonical redirect, #1359) rewrites
 * it too, keeping where it was reached from. Anything else pushes a new entry
 * naming the page left, for the next page's "Back to ..." (#2992).
 */
export function recordVisit(target: string, from: string, how: "push" | "replace" | "tab", leftName: () => string | undefined): void {
  const prior = navState();
  if (how === "tab") {
    window.history.replaceState({ ...prior }, "", target);
    return;
  }
  if (how === "replace") {
    window.history.replaceState({ appNav: true, from, fromName: prior.fromName }, "", target);
    return;
  }
  window.history.pushState({ appNav: true, from, fromName: leftName() }, "", target);
}

/** HistoryEntry is one entry of the browser's history, as a page was shown at it. */
export interface HistoryEntry {
  href: string;
  state: unknown;
}

/**
 * returnToEntry puts a page back at its own entry after Back or Forward moved
 * off it and the reader chose to stay (#3552). After a Back that is the
 * history they had, less any entries forward of the page.
 */
export function returnToEntry(entry: HistoryEntry): void {
  window.history.pushState(entry.state, "", entry.href);
}

/** placeName is the name the current page gave itself, for the entry navigated to next. */
export function placeName(): string | undefined {
  return navState().placeName;
}

/**
 * usePlaceName records the page's own name in its history entry, so the page
 * opened from it says "Back to <name>". Called by pages named by a person:
 * a project, a collection, a site, an application. A page that stays open
 * while its address changes (a project moving between its knowledge pages,
 * #3048) names each entry it is shown at.
 */
export function usePlaceName(name: string | undefined): void {
  const address = window.location.href;
  useEffect(() => {
    if (!name) return;
    window.history.replaceState({ ...navState(), placeName: name }, "", window.location.href);
  }, [name, address]);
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
