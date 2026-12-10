import { FileCode2 } from "lucide-react";
import type { PortalScriptRow } from "@/api/portal/hooks/scripts";
import type { ListSort, ScriptSortKey } from "@/components/listSort";
import { EmptyState } from "@/components/patterns/EmptyState";
import type { ViewMode } from "@/components/listView";
import { ScriptGrid } from "./ScriptGrid";
import { ScriptTable } from "./ScriptTable";

/** Who is reading a listing: an owner's own page or the administrator's section. */
export type Audience = "owner" | "admin";

export function ScriptsSection({
  rows,
  audience,
  basePath,
  isLoading,
  narrowed,
  mine,
  sort,
  onSort,
  onNavigate,
  view,
}: {
  view: ViewMode;
  rows: PortalScriptRow[];
  audience: Audience;
  basePath: string;
  isLoading: boolean;
  narrowed: boolean;
  mine: boolean;
  sort: ListSort<ScriptSortKey>;
  onSort: (key: ScriptSortKey) => void;
  onNavigate: (path: string) => void;
}) {
  if (isLoading) {
    return <p className="text-sm text-muted-foreground">Loading...</p>;
  }
  if (rows.length === 0) {
    return <NothingToList audience={audience} narrowed={narrowed} mine={mine} />;
  }
  if (view === "grid") {
    return <ScriptGrid rows={rows} basePath={basePath} onNavigate={onNavigate} />;
  }
  return <ScriptTable rows={rows} basePath={basePath} sort={sort} onSort={onSort} onNavigate={onNavigate} />;
}

// NothingToList is the empty listing, which is four different statements
// depending on who is reading, whose scripts they asked for and whether they
// narrowed it themselves.
function NothingToList({
  audience,
  narrowed,
  mine,
}: {
  audience: Audience;
  narrowed: boolean;
  mine: boolean;
}) {
  if (narrowed) {
    return (
      <EmptyState icon={FileCode2}>
        No automation you can see matches that. Clear the search or the filters above to
        see the rest.
      </EmptyState>
    );
  }
  if (audience === "admin" || !mine) {
    return (
      <EmptyState icon={FileCode2}>
        No automations exist yet. An agent creates one as a script through the
        manage_script tool, or a person writes one on their own Automations page; it
        appears here as soon as it exists.
      </EmptyState>
    );
  }
  return (
    <EmptyState icon={FileCode2}>
      You have no automations of your own yet. Choose All to see everyone's, including the
      ones that run for you. Ask an agent to automate a report or an export you run
      repeatedly: an automation runs as soon as it is saved, under the access you hold.
    </EmptyState>
  );
}
