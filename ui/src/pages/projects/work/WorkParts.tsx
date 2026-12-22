import { FolderKanban } from "lucide-react";
import type { ProjectView } from "@/api/portal/hooks/projects";
import { sortNames } from "@/lib/sortByName";

/** teamOf is the addresses of the people on a project's team, its own and inherited. */
export function teamOf(view: Pick<ProjectView, "team">): string[] {
  const all = [...view.team.own, ...view.team.inherited].map((m) => m.email ?? "").filter(Boolean);
  return sortNames(new Set(all));
}

/** NotFound is a board the reader cannot open, worded as one that is not there. */
export function NotFound({ what = "Project not found" }: { what?: string }) {
  return (
    <div className="mt-10 flex flex-col items-center gap-2.5 rounded-md border px-6 py-14 text-center">
      <FolderKanban className="size-7 text-muted-foreground" aria-hidden="true" />
      <h2 className="text-lg font-semibold">{what}</h2>
      <p className="max-w-prose text-sm text-muted-foreground">There is nothing at this address that you can open. If someone sent you the link, ask them to add you to the team.</p>
    </div>
  );
}
