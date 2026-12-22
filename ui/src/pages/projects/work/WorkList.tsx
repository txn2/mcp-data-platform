import { useState } from "react";
import { AlertTriangle, ChevronDown, ChevronRight, Layers } from "lucide-react";
import type { Epic, WorkItem } from "@/api/portal/hooks/work";
import { StateIcon } from "./StateIcon";
import { Avatar } from "./WorkBoard";
import { dueText, EPIC_STATUS_LABEL, person, progress, STATE_LABEL } from "./workModel";

// WorkList is a project's epics as a table (#3260): each with its kind, how
// far its work is, its state, owner and due date, opening onto its work items.

const SHOWN = 5;

export function WorkList({
  epics,
  items,
  onOpenEpic,
  onOpenItem,
  onShowEpic,
}: {
  epics: Epic[];
  items: WorkItem[];
  onOpenEpic: (e: Epic) => void;
  onOpenItem: (it: WorkItem) => void;
  /** onShowEpic shows every work item of an epic, on the board. */
  onShowEpic: (e: Epic) => void;
}) {
  const [open, setOpen] = useState<Record<string, boolean>>({});
  return (
    <div className="overflow-x-auto rounded-md border">
      <table className="w-full text-sm">
        <thead className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
          <tr>
            <th scope="col" className="w-[34%] px-3 py-2 font-medium">
              Epic
            </th>
            <th scope="col" className="px-3 py-2 font-medium">
              Kind
            </th>
            <th scope="col" className="px-3 py-2 font-medium">
              Progress
            </th>
            <th scope="col" className="px-3 py-2 font-medium">
              State
            </th>
            <th scope="col" className="px-3 py-2 font-medium">
              Owner
            </th>
            <th scope="col" className="px-3 py-2 font-medium">
              Due
            </th>
          </tr>
        </thead>
        <tbody>
          {epics.map((e) => (
            <EpicRows
              key={e.id}
              epic={e}
              items={items.filter((it) => it.epic === e.id)}
              open={!!open[e.id]}
              onToggle={() => setOpen((o) => ({ ...o, [e.id]: !o[e.id] }))}
              onOpenEpic={onOpenEpic}
              onOpenItem={onOpenItem}
              onShowEpic={onShowEpic}
            />
          ))}
        </tbody>
      </table>
    </div>
  );
}

function EpicRows({
  epic,
  items,
  open,
  onToggle,
  onOpenEpic,
  onOpenItem,
  onShowEpic,
}: {
  epic: Epic;
  items: WorkItem[];
  open: boolean;
  onToggle: () => void;
  onOpenEpic: (e: Epic) => void;
  onOpenItem: (it: WorkItem) => void;
  onShowEpic: (e: Epic) => void;
}) {
  const risk = epic.at_risk[0];
  return (
    <>
      <tr className="border-b last:border-0">
        <td className="px-3 py-2">
          <div className="flex items-center gap-2">
            <button type="button" aria-expanded={open} aria-label={`Show work items of ${epic.title}`} className="inline-flex size-6 items-center justify-center rounded hover:bg-muted" onClick={onToggle}>
              {open ? <ChevronDown className="size-3.5" aria-hidden="true" /> : <ChevronRight className="size-3.5" aria-hidden="true" />}
            </button>
            <Layers className="size-4 flex-none text-primary" aria-hidden="true" />
            <div className="min-w-0">
              <button type="button" className="font-medium hover:underline" onClick={() => onOpenEpic(epic)}>
                {epic.title}
              </button>
              {risk && (
                <div className="text-xs text-amber-700 dark:text-amber-400">
                  At risk: {risk.reference} is due {dueText(risk.due)}, after the epic
                </div>
              )}
            </div>
          </div>
        </td>
        <td className="px-3 py-2 text-muted-foreground">{epic.perpetual ? "Ongoing" : "Dated"}</td>
        <td className="px-3 py-2">
          <Progress epic={epic} />
        </td>
        <td className="px-3 py-2">
          <span className="inline-flex items-center gap-1.5">
            {EPIC_STATUS_LABEL[epic.status] ?? epic.status}
            {epic.at_risk.length > 0 && (
              <span className="inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 text-xs text-amber-700 dark:text-amber-400">
                <AlertTriangle className="size-3" aria-hidden="true" />
                At risk
              </span>
            )}
          </span>
        </td>
        <td className="px-3 py-2">
          {epic.owner ? (
            <span className="flex items-center gap-1.5 whitespace-nowrap">
              <Avatar email={epic.owner} />
              {person(epic.owner)}
            </span>
          ) : (
            "—"
          )}
        </td>
        <td className="px-3 py-2 font-mono text-muted-foreground">{epic.due ? dueText(epic.due) : "—"}</td>
      </tr>
      {open && <ItemRows epic={epic} items={items} onOpenItem={onOpenItem} onShowEpic={onShowEpic} />}
    </>
  );
}

function Progress({ epic }: { epic: Epic }) {
  if (epic.perpetual) {
    return (
      <span className="text-muted-foreground">
        {epic.counts.open} open, {epic.counts.closed_lately} closed in the last 14 days
      </span>
    );
  }
  return (
    <div className="flex items-center gap-2">
      <span className="h-1.5 w-28 overflow-hidden rounded-full bg-muted" aria-hidden="true">
        <span className="block h-full bg-green-600" style={{ width: `${progress(epic)}%` }} />
      </span>
      <span className="whitespace-nowrap text-muted-foreground">
        {epic.counts.closed} of {epic.counts.total} closed
      </span>
    </div>
  );
}

function ItemRows({ epic, items, onOpenItem, onShowEpic }: { epic: Epic; items: WorkItem[]; onOpenItem: (it: WorkItem) => void; onShowEpic: (e: Epic) => void }) {
  if (items.length === 0) {
    return (
      <tr className="border-b">
        <td colSpan={6} className="py-2 pl-16 text-muted-foreground">
          No work items on the board in {epic.title}.
        </td>
      </tr>
    );
  }
  return (
    <>
      {items.slice(0, SHOWN).map((it) => (
        <tr key={it.id} className="border-b">
          <td className="py-2 pl-16 pr-3">
            <div className="flex items-center gap-2">
              <span className="font-mono text-xs text-muted-foreground">{it.reference}</span>
              <button type="button" className="text-left hover:underline" onClick={() => onOpenItem(it)}>
                {it.title}
              </button>
            </div>
          </td>
          <td />
          <td />
          <td className="px-3 py-2">
            <span className="inline-flex items-center gap-1.5">
              <StateIcon state={it.state} />
              {STATE_LABEL[it.state]}
              {it.state === "closed" && it.outcome && `, ${it.outcome}`}
            </span>
          </td>
          <td className="px-3 py-2">
            <span className="flex items-center gap-1.5 whitespace-nowrap">
              <Avatar email={it.assignee} />
              {person(it.assignee) || "Nobody"}
            </span>
          </td>
          <td className="px-3 py-2">
            {it.late ? (
              <span className="inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 text-xs text-amber-700 dark:text-amber-400">
                <AlertTriangle className="size-3" aria-hidden="true" />
                Late, {dueText(it.due)}
              </span>
            ) : (
              <span className="font-mono text-muted-foreground">{dueText(it.due) || "—"}</span>
            )}
          </td>
        </tr>
      ))}
      {items.length > SHOWN && (
        <tr className="border-b">
          <td colSpan={6} className="py-2 pl-16">
            <button type="button" className="text-primary hover:underline" onClick={() => onShowEpic(epic)}>
              {items.length - SHOWN} more work items in {epic.title}
            </button>
          </td>
        </tr>
      )}
    </>
  );
}
