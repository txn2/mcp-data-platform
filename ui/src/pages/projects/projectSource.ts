import { useMemo } from "react";
import { FolderKanban } from "lucide-react";

import { findProjects } from "@/api/portal/hooks/projectList";
import type { ProjectRow } from "@/api/portal/hooks/projectHeader";
import type { PickItem, PickSource } from "@/lib/picker";

const placeOf = (p: ProjectRow) => {
  const above = p.path?.map((x) => x.name).join(" › ");
  return p.parent_hidden ? "In a project you cannot open" : above ? `In ${above}` : undefined;
};

const itemOf = (p: ProjectRow, reasonOf: (p: ProjectRow) => string | undefined): PickItem => ({ id: p.id, name: p.name, detail: placeOf(p), icon: FolderKanban, reason: reasonOf(p) });

/** The active projects a reader can open. `reasonOf` says why one of them cannot be chosen. */
export function useProjectSource(reasonOf: (p: ProjectRow) => string | undefined = () => undefined): PickSource {
  return useMemo(() => ({
    word: ["project", "projects"],
    placeholder: "Search projects",
    search: async (text, signal) => {
      const found = await findProjects(text, signal);
      return { items: found.items.map((p) => itemOf(p, reasonOf)), total: found.total };
    },
  }), [reasonOf]);
}
