import { useCallback, useState } from "react";
import { useAuthStore } from "@/stores/auth";
import { compareOrdinal } from "@/lib/sortByName";

// What a reader chose on a project's Overview (#3000), kept in this browser:
// whether the brief is shrunk, per project, and which sections are
// collapsed, per project and per reader.

function read(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

function write(key: string, value: string | null): void {
  try {
    if (value === null) window.localStorage.removeItem(key);
    else window.localStorage.setItem(key, value);
  } catch {
    // A browser that keeps nothing still shows the page; the choice lasts the visit.
  }
}

/** briefKey is where a project's brief remembers being shrunk. */
export const briefKey = (project: string) => `project-brief-shrunk:${project}`;

/** useBriefShrunk is whether the project's brief is shrunk, and the toggle; open by default. */
export function useBriefShrunk(project: string): [boolean, () => void] {
  const key = briefKey(project);
  const [shrunk, setShrunk] = useState(() => read(key) === "1");
  const toggle = useCallback(() => {
    setShrunk((was) => {
      write(key, was ? null : "1");
      return !was;
    });
  }, [key]);
  return [shrunk, toggle];
}

/** sectionsKey is where one reader's collapsed sections of one project are kept. */
export const sectionsKey = (reader: string, project: string) => `project-sections-collapsed:${reader}:${project}`;

function readSections(key: string): string[] {
  try {
    const v: unknown = JSON.parse(read(key) ?? "[]");
    return Array.isArray(v) ? v.filter((s): s is string => typeof s === "string") : [];
  } catch {
    return [];
  }
}

/** useCollapsedSections is which of a project's sections the reader collapsed, and the toggle. */
export function useCollapsedSections(project: string): [Set<string>, (section: string) => void] {
  const user = useAuthStore((s) => s.user);
  const key = sectionsKey(user?.user_id || user?.email || "anonymous", project);
  const [collapsed, setCollapsed] = useState(() => new Set(readSections(key)));
  const toggle = useCallback(
    (section: string) => {
      setCollapsed((was) => {
        const next = new Set(was);
        if (next.has(section)) next.delete(section);
        else next.add(section);
        write(key, next.size ? JSON.stringify([...next].sort(compareOrdinal)) : null);
        return next;
      });
    },
    [key],
  );
  return [collapsed, toggle];
}
