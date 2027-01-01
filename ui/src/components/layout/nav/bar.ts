import { useCallback, useState } from "react";
import { portalNavItems, type PortalSection } from "./navItems";

// Which sections stand in the bar on the left (#3290). The choice is the
// reader's and stays in this browser.

const STORAGE_KEY = "portal-bar";

/** So that no section is ever below the edge of a small laptop's screen. */
export const BAR_HOLDS = 8;

/** The bar of a reader who has not chosen (#3641). */
const AT_FIRST = ["/", "/feedback", "/chat", "/work", "/projects", "/assets", "/resources"];

const WORK = "/work";

/**
 * The sections with a number that came after the bar could be chosen: Work,
 * which left the Inbox (#3709), and Chat (#3602). A bar chosen before then gets
 * each of them once, where there is room, so that its number is seen: whoever
 * takes it out does so for good.
 */
const CAME_LATER = [
  { path: WORK, key: "portal-bar-work" },
  { path: "/chat", key: "portal-bar-chat" },
];

/** The sections that came after the bar was chosen. Each is told of once. */
function cameSince(): string[] {
  const since = CAME_LATER.filter(({ key }) => localStorage.getItem(key) === null);
  since.forEach(({ key }) => localStorage.setItem(key, "1"));
  return since.map(({ path }) => path);
}

const known = new Set(portalNavItems.map((s) => s.path));

function readBar(): string[] {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "null");
    if (!Array.isArray(kept)) return AT_FIRST;
    const bar = [...new Set(kept.map((p) => (p === "/my-work" ? WORK : p)))].filter((p): p is string => typeof p === "string" && known.has(p)).slice(0, BAR_HOLDS);
    const more = cameSince().filter((p) => !bar.includes(p)).slice(0, BAR_HOLDS - bar.length);
    if (more.length === 0) return bar;
    writeBar([...bar, ...more]);
    return [...bar, ...more];
  } catch {
    return AT_FIRST;
  }
}

function writeBar(paths: string[]) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(paths));
    CAME_LATER.forEach(({ key }) => localStorage.setItem(key, "1"));
  } catch {
    // Storage is blocked: the choice lasts as long as the page.
  }
}

export interface Bar {
  paths: string[];
  full: boolean;
  /** Puts a section in the bar, or takes it out. A full bar takes no more. */
  toggle: (path: string) => void;
}

/** useBar is the reader's bar. Home is always in it. */
export function useBar(): Bar {
  const [paths, setPaths] = useState(readBar);
  const toggle = useCallback((path: string) => {
    setPaths((was) => {
      const next = was.includes(path) ? was.filter((p) => p !== path) : was.length < BAR_HOLDS ? [...was, path] : was;
      writeBar(next);
      return next;
    });
  }, []);
  return { paths, full: paths.length >= BAR_HOLDS, toggle };
}

/** The sections the bar shows, in their own order: the chosen ones, and the one the reader is in. */
export function inBar(sections: PortalSection[], paths: string[], here: string | undefined): PortalSection[] {
  return sections.filter((s) => s.path === "/" || s.path === here || paths.includes(s.path));
}
