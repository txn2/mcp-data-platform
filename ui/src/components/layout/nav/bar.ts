import { useCallback, useState } from "react";
import { portalNavItems, type PortalSection } from "./navItems";

// Which sections stand in the bar on the left (#3290). The choice is the
// reader's and stays in this browser.

const STORAGE_KEY = "portal-bar";

/** So that no section is ever below the edge of a small laptop's screen. */
export const BAR_HOLDS = 8;

/** The bar of a reader who has not chosen (#3641). */
const AT_FIRST = ["/", "/feedback", "/work", "/projects", "/assets", "/resources"];

/**
 * Work left the Inbox for a section of its own, and its number with it
 * (#3709). A bar chosen before then gets it once, where there is room, so that
 * the number is not lost: whoever takes it out does so for good.
 */
const WORK = "/work";
const WORK_KEY = "portal-bar-work";

/** Whether the bar was chosen before Work was a section. */
function isFromBefore(): boolean {
  const before = localStorage.getItem(WORK_KEY) === null;
  if (before) localStorage.setItem(WORK_KEY, "1");
  return before;
}

const known = new Set(portalNavItems.map((s) => s.path));

function readBar(): string[] {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "null");
    if (!Array.isArray(kept)) return AT_FIRST;
    const bar = [...new Set(kept.map((p) => (p === "/my-work" ? WORK : p)))].filter((p): p is string => typeof p === "string" && known.has(p)).slice(0, BAR_HOLDS);
    if (!isFromBefore() || bar.includes(WORK) || bar.length >= BAR_HOLDS) return bar;
    writeBar([...bar, WORK]);
    return [...bar, WORK];
  } catch {
    return AT_FIRST;
  }
}

function writeBar(paths: string[]) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(paths));
    localStorage.setItem(WORK_KEY, "1");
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
