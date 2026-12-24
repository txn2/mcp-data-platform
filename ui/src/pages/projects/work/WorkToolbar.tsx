import { useState } from "react";
import { Archive, ChevronDown, Columns3, Layers, Link2, List, Plus } from "lucide-react";
import type { Epic } from "@/api/portal/hooks/work";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { filtering, type DueFilter, type WorkFilter } from "./workModel";

export type WorkView = "board" | "list" | "archive";

const SELECT = "h-8 rounded-md border bg-background px-2 text-xs";

// WorkToolbar is how the Work tab is shown and narrowed (#3260): board, list
// or archive (#3575), by epic, assignee and due date, and the two ways to add
// work. The archive has filters of its own.
export function WorkToolbar({
  view,
  filter,
  epics,
  team,
  canWrite,
  onView,
  onFilter,
  onNewEpic,
  onNewItem,
}: {
  view: WorkView;
  filter: WorkFilter;
  epics: Epic[];
  team: string[];
  canWrite: boolean;
  onView: (v: WorkView) => void;
  onFilter: (f: WorkFilter) => void;
  onNewEpic: () => void;
  onNewItem: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <SegmentedControl<WorkView>
        label="View"
        value={view}
        onChange={onView}
        options={[
          { value: "board", label: "Board", text: "Board", icon: Columns3 },
          { value: "list", label: "List", text: "List", icon: List },
          { value: "archive", label: "Archive", text: "Archive", icon: Archive },
        ]}
      />
      {view !== "archive" && <BoardFilters filter={filter} epics={epics} team={team} onFilter={onFilter} />}
      <span className="ml-auto flex flex-wrap gap-2">
        {view !== "archive" && filtering(filter) && <CopyLink />}
        {canWrite && (
          <>
            <Button type="button" variant="outline" size="sm" onClick={onNewEpic}>
              <Layers aria-hidden="true" />
              New epic
            </Button>
            <Button type="button" size="sm" onClick={onNewItem}>
              <Plus aria-hidden="true" />
              New work item
            </Button>
          </>
        )}
      </span>
    </div>
  );
}

function BoardFilters({ filter, epics, team, onFilter }: { filter: WorkFilter; epics: Epic[]; team: string[]; onFilter: (f: WorkFilter) => void }) {
  return (
    <>
      <EpicMenu epics={epics} value={filter.epics} onChange={(e) => onFilter({ ...filter, epics: e })} />
      <select aria-label="Assignee" className={SELECT} value={filter.assignee} onChange={(e) => onFilter({ ...filter, assignee: e.target.value })}>
        <option value="">Assignee: anyone</option>
        <option value="me">Assignee: me</option>
        <option value="none">Assignee: nobody</option>
        {team.map((m) => (
          <option key={m} value={m}>
            Assignee: {m}
          </option>
        ))}
      </select>
      <select aria-label="Due" className={SELECT} value={filter.due} onChange={(e) => onFilter({ ...filter, due: e.target.value as DueFilter })}>
        <option value="any">Due: any time</option>
        <option value="late">Due: late</option>
        <option value="week">Due: this week</option>
      </select>
    </>
  );
}

function EpicMenu({ epics, value, onChange }: { epics: Epic[]; value: string[]; onChange: (v: string[]) => void }) {
  const said = value.length === 0 ? "any" : value.map((id) => epics.find((e) => e.id === id)?.title ?? id).join(", ");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant={value.length ? "secondary" : "outline"} size="sm" className="max-w-xs">
          <span className="truncate">Epic: {said}</span>
          <ChevronDown aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 overflow-y-auto">
        {epics.map((e) => (
          <DropdownMenuCheckboxItem
            key={e.id}
            checked={value.includes(e.id)}
            onSelect={(ev) => ev.preventDefault()}
            onCheckedChange={(on) => onChange(on === true ? [...value, e.id] : value.filter((v) => v !== e.id))}
          >
            {e.title}
          </DropdownMenuCheckboxItem>
        ))}
        {value.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => onChange([])}>Clear</DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function CopyLink() {
  const [copied, setCopied] = useState(false);
  const copy = () => {
    void navigator.clipboard?.writeText(window.location.href).then(() => setCopied(true));
  };
  return (
    <Button type="button" variant="ghost" size="sm" onClick={copy}>
      <Link2 aria-hidden="true" />
      {copied ? "Link copied" : "Copy link"}
    </Button>
  );
}
