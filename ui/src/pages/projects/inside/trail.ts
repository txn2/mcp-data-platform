import { useCallback, useMemo, type MouseEvent } from "react";

import type { Navigate } from "../words";

// Links in a project's knowledge open inside the project (#3000, #3325). What
// was opened is in the address, ?open=<kind>:<id>,... on the page it was
// opened from, so Back and a reload show the same thing. Everything else a link
// of the portal leads to opens its own page.

export type OpenKind = "knowledge_page" | "asset" | "resource";

export interface Opened {
  kind: OpenKind;
  id: string;
}

const KINDS: OpenKind[] = ["knowledge_page", "asset", "resource"];

// An id read off the address goes into an API path, so one that could step out
// of its route is never opened.
const ID_SHAPE = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;

/** The pages that open inside, and what each shows. */
const ROUTES: [RegExp, OpenKind][] = [
  [/^\/knowledge\/pages\/([^/]+)$/, "knowledge_page"],
  [/^\/projects\/[^/]+\/knowledge\/([^/]+)$/, "knowledge_page"],
  [/^\/assets\/([^/]+)$/, "asset"],
  [/^\/resources\/([^/]+)$/, "resource"],
];

function idIn(segment: string): string | null {
  try {
    const id = decodeURIComponent(segment);
    return ID_SHAPE.test(id) ? id : null;
  } catch {
    return null;
  }
}

const inShell = (path: string) => (path.startsWith("/portal/") ? path.slice("/portal".length) : path);

/** What a path of the portal opens inside the project, or null when it opens its own page. */
export function opensInside(path: string): Opened | null {
  const at = inShell(path.split(/[?#]/)[0] ?? "");
  for (const [route, kind] of ROUTES) {
    const found = route.exec(at);
    if (!found) continue;
    const id = idIn(found[1]!);
    return !id || (kind === "resource" && id === "lib") ? null : { kind, id };
  }
  return null;
}

const search = (location: string) => new URLSearchParams(location.split("?")[1]?.split("#")[0] ?? "");

/** What was opened, in order, read off the address. */
export function readTrail(location: string): Opened[] {
  return (search(location).get("open") ?? "").split(",").flatMap((part) => {
    const at = part.indexOf(":");
    const kind = part.slice(0, at) as OpenKind;
    const id = part.slice(at + 1);
    return at > 0 && ID_SHAPE.test(id) && KINDS.includes(kind) ? [{ kind, id }] : [];
  });
}

/** The page at `base` with these opened on it, the last one being written when `editing`. */
export function trailPath(base: string, trail: Opened[], editing = false): string {
  if (trail.length === 0) return base;
  const q = new URLSearchParams({ open: trail.map((o) => `${o.kind}:${o.id}`).join(",") });
  if (editing) q.set("edit", "1");
  return `${base}?${q}`;
}

/** Goes back when that is where the last step came from, so that the page's way back and the browser's are one. */
export function returnTo(target: string, onNavigate: Navigate): void {
  const state = window.history.state as { appNav?: boolean; from?: string } | null;
  if (state?.appNav && inShell(state.from ?? "") === target) window.history.back();
  else onNavigate(target);
}

export interface Trail {
  trail: Opened[];
  editing: boolean;
  /** What the links of a text use. */
  follow: Navigate;
  /** Back to the nth one opened, 0 for where the reader started. */
  to: (n: number) => void;
  edit: () => void;
  /** Leaves the editor for the page. */
  edited: () => void;
}

/** What was opened from the page at `base`. Opening something for the second time goes back to it. */
export function useTrail(base: string, location: string, onNavigate: Navigate): Trail {
  const trail = useMemo(() => readTrail(location), [location]);
  const follow = useCallback<Navigate>((path) => {
    const target = opensInside(path);
    if (!target) return onNavigate(inShell(path));
    const seen = trail.findIndex((o) => o.kind === target.kind && o.id === target.id);
    onNavigate(trailPath(base, seen < 0 ? [...trail, target] : trail.slice(0, seen + 1)));
  }, [base, trail, onNavigate]);
  return {
    trail,
    editing: trail.length > 0 && search(location).get("edit") === "1",
    follow,
    to: (n) => returnTo(trailPath(base, trail.slice(0, n)), onNavigate),
    edit: () => onNavigate(trailPath(base, trail, true)),
    edited: () => returnTo(trailPath(base, trail), onNavigate),
  };
}

// The addresses under /portal/ the server answers itself: a shared link,
// signing in and out, map files and bundled scripts.
const SERVED = /^\/portal\/(view|auth|maps|vendor)(\/|$)/;

/** The page of this portal that an address names, or null for another site's and what the server answers itself. */
function portalPath(url: URL): string | null {
  if (url.origin !== window.location.origin) return null;
  const rest = url.search + url.hash;
  if (url.pathname.startsWith("/portal/")) return SERVED.test(url.pathname) ? null : inShell(url.pathname) + rest;
  return opensInside(url.pathname) ? url.pathname + rest : null;
}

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

/** Follows a plain link of a text inside the portal. A click with a key held is the browser's, as is one that was dealt with. */
export function followOnClick(follow: Navigate) {
  return (e: MouseEvent<HTMLElement>) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const path = linkPath(e.target as Element);
    if (!path) return;
    e.preventDefault();
    follow(path);
  };
}
