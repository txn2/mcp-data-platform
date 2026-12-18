import { MoreHorizontal, Pin } from "lucide-react";
import type { PageArrangement } from "@/api/portal/hooks/projectPages";
import type { ProjectItem } from "@/api/portal/hooks/projects";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { moved, orderOf } from "./pageOrder";

/** Arranging is what a lead may do to the linked pages: set their order, pin one, unlink one. */
export interface Arranging {
  arrangement: PageArrangement;
  onArrange: (a: PageArrangement) => void;
  onUnlink: (id: string) => void;
}

/**
 * LinkedPagesHeading is the Linked pages heading and, for a lead with no
 * search typed, the order control: A–Z, or the order a lead set (#3145).
 */
export function LinkedPagesHeading({ shown, arranging }: { shown: ProjectItem[]; arranging?: Arranging }) {
  const a = arranging?.arrangement;
  const set = a && a.order.length > 0;
  return (
    <div className="flex items-center gap-2 pb-1 pl-[26px] pr-1 pt-3">
      <h3 id="linked-pages" className="text-xs font-semibold text-muted-foreground">
        Linked pages
      </h3>
      {arranging && a && (
        <select
          aria-label="Order"
          className="ml-auto h-7 rounded-md border bg-background px-1.5 text-xs"
          value={set ? "set" : "az"}
          onChange={(e) => arranging.onArrange({ ...a, order: e.target.value === "set" ? orderOf(shown, a.pinned) : [] })}
        >
          <option value="az">A–Z</option>
          <option value="set">By the order set</option>
        </select>
      )}
    </div>
  );
}

/** LinkedPageMenu is a lead's menu on one linked page: pin it to the top, move it, unlink it. */
export function LinkedPageMenu({ item, shown, arranging }: { item: ProjectItem; shown: ProjectItem[]; arranging: Arranging }) {
  const { arrangement: a, onArrange, onUnlink } = arranging;
  const pinned = a.pinned === item.id;
  const rest = shown.filter((it) => it.id !== a.pinned);
  const at = rest.findIndex((it) => it.id === item.id);
  const move = (step: -1 | 1) => onArrange({ ...a, order: moved(shown, a.pinned, item.id, step) });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button type="button" className="flex h-6 w-6 shrink-0 items-center justify-center rounded hover:bg-muted" aria-label={`Arrange ${item.name}`}>
          <MoreHorizontal className="size-3.5" aria-hidden />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-44">
        <DropdownMenuItem onSelect={() => onArrange({ ...a, pinned: pinned ? "" : item.id })}>{pinned ? "Unpin" : "Pin to the top"}</DropdownMenuItem>
        <DropdownMenuItem disabled={pinned || at <= 0} onSelect={() => move(-1)}>
          Move up
        </DropdownMenuItem>
        <DropdownMenuItem disabled={pinned || at < 0 || at >= rest.length - 1} onSelect={() => move(1)}>
          Move down
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => onUnlink(item.id)}>Unlink</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** PinMark marks the pinned page in the list. */
export function PinMark() {
  return <Pin className="mr-1 inline size-3 align-[-1px] text-muted-foreground" aria-label="Pinned" />;
}
