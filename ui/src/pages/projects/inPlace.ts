import { useCallback, useMemo, type MouseEvent } from "react";

// Links in a project's knowledge open in place (#3000, #3048): a link to a
// knowledge page, an asset or a resource shows that page inside the project,
// where the brief or the page being read was, with Back (the page before) and
// home (the page the reader started from). Each page opened is one history
// entry, ?open=<kind>:<id>,... on the address it was opened from, so the
// browser's Back does what Back does and a reload shows the same page. Any
// other portal link opens its page, and a link to another site opens in a new
// tab. The Overview and the Knowledge tab both read through this.

export type OpenKind = "knowledge_page" | "asset" | "resource";

/** Opened is one page opened inside the project. */
export interface Opened {
  kind: OpenKind;
  id: string;
}

const KINDS: OpenKind[] = ["knowledge_page", "asset", "resource"];

// ID_SHAPE is the form every knowledge page, asset and resource id takes. An
// id is put into an API path as written, so one read off the address that
// could step out of its route (a "/", a "..") is never opened.
const ID_SHAPE = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;

/** decodedID is the path segment as an id, or null when it is not one. */
function decodedID(segment: string): string | null {
  try {
    const id = decodeURIComponent(segment);
    return ID_SHAPE.test(id) ? id : null;
  } catch {
    return null;
  }
}

/** The portal's routes whose page opens in place, and the kind each shows. */
const ROUTES: [RegExp, OpenKind][] = [
  [/^\/knowledge\/pages\/([^/]+)$/, "knowledge_page"],
  [/^\/projects\/[^/]+\/knowledge\/([^/]+)$/, "knowledge_page"],
  [/^\/assets\/([^/]+)$/, "asset"],
  [/^\/resources\/([^/]+)$/, "resource"],
];

/**
 * inPlaceTarget is the page a portal address opens in place, or null for an
 * address that opens as it always has: the knowledge page (a project's
 * included), asset and resource routes, with or without the /portal prefix,
 * and nothing under them.
 */
export function inPlaceTarget(path: string): Opened | null {
  let p = path.split(/[?#]/)[0] ?? "";
  if (p.startsWith("/portal/")) p = p.slice("/portal".length);
  for (const [route, kind] of ROUTES) {
    const m = route.exec(p);
    if (!m) continue;
    const id = decodedID(m[1]!);
    return !id || (kind === "resource" && id === "lib") ? null : { kind, id };
  }
  return null;
}

const params = (location: string) => new URLSearchParams(location.split("?")[1]?.split("#")[0] ?? "");

/** readTrail is the pages opened inside the project, read off its address. */
export function readTrail(location: string): Opened[] {
  const raw = params(location).get("open");
  if (!raw) return [];
  const out: Opened[] = [];
  for (const part of raw.split(",")) {
    const at = part.indexOf(":");
    const kind = part.slice(0, at) as OpenKind;
    const id = part.slice(at + 1);
    if (at > 0 && ID_SHAPE.test(id) && KINDS.includes(kind)) out.push({ kind, id });
  }
  return out;
}

/** trailPath is base with these pages opened on it, the last one in the editor when editing. */
export function trailPath(base: string, trail: Opened[], editing = false): string {
  if (trail.length === 0) return base;
  const q = new URLSearchParams({ open: trail.map((o) => `${o.kind}:${o.id}`).join(",") });
  if (editing) q.set("edit", "1");
  return `${base}?${q}`;
}

type Nav = (path: string) => void;

/**
 * returnTo goes to target: back to it when it is the history entry before
 * this one, so the page's Back and the browser's are one move, else a new
 * entry.
 */
function returnTo(target: string, onNavigate: Nav): void {
  const state = window.history.state as { appNav?: boolean; from?: string } | null;
  if (state?.appNav && state.from === target) {
    window.history.back();
    return;
  }
  onNavigate(target);
}

/** InPlace is the trail of pages opened from one page, and the moves through it. */
export interface InPlace {
  trail: Opened[];
  /** The last page of the trail is in the knowledge editor (#3048). */
  editing: boolean;
  /** The navigator a body's links use: what opens in place is opened, anything else navigates. */
  follow: Nav;
  back: () => void;
  home: () => void;
  to: (n: number) => void;
  edit: () => void;
  edited: () => void;
}

/** useInPlace is the trail opened from the page at base, read off location. */
export function useInPlace(base: string, location: string, onNavigate: Nav): InPlace {
  const trail = useMemo(() => readTrail(location), [location]);
  const follow = useCallback(
    (path: string) => {
      const target = inPlaceTarget(path);
      onNavigate(target ? trailPath(base, [...trail, target]) : path);
    },
    [base, trail, onNavigate],
  );
  return {
    trail,
    editing: trail.length > 0 && params(location).get("edit") === "1",
    follow,
    back: () => returnTo(trailPath(base, trail.slice(0, -1)), onNavigate),
    home: () => onNavigate(base),
    to: (n: number) => onNavigate(trailPath(base, trail.slice(0, n))),
    edit: () => onNavigate(trailPath(base, trail, true)),
    edited: () => returnTo(trailPath(base, trail), onNavigate),
  };
}

/**
 * followOnClick catches a click on a plain link in rendered markdown to this
 * portal (a link written as an address rather than a reference) and follows
 * it inside the portal, so it opens in place, or on its own page with a way
 * back. A modified click is the browser's, and so is a link a reference's own
 * control already took.
 */
export function followOnClick(follow: Nav) {
  return (e: MouseEvent<HTMLElement>) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const path = linkPath(e.target as Element);
    if (!path) return;
    e.preventDefault();
    follow(path);
  };
}

// The addresses under /portal/ the server answers itself, not the portal's
// own pages: a shared link, signing in and out, map files and bundled scripts.
const SERVED = /^\/portal\/(view|auth|maps|vendor)(\/|$)/;

/** linkPath is the portal page a clicked same-tab link goes to, as the shell navigates to it, or null. */
function linkPath(el: Element): string | null {
  const a = el.closest?.("a[href]");
  if (!(a instanceof HTMLAnchorElement) || a.target === "_blank") return null;
  const href = a.getAttribute("href") ?? "";
  if (href.startsWith("#")) return null;
  try {
    return portalPath(new URL(href, window.location.origin));
  } catch {
    return null;
  }
}

/** portalPath is the portal page an address names, or null for another site's and for what the server answers itself. */
function portalPath(url: URL): string | null {
  if (url.origin !== window.location.origin) return null;
  const rest = url.search + url.hash;
  if (url.pathname.startsWith("/portal/")) return SERVED.test(url.pathname) ? null : url.pathname.slice("/portal".length) + rest;
  return inPlaceTarget(url.pathname) ? url.pathname + rest : null;
}
