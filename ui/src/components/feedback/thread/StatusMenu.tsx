import { Check, ChevronDown } from "lucide-react";
import type { ThreadEvent, ThreadStatus } from "@/api/portal/types";
import { STATUS_UNDO_MS } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { StatusMark } from "@/components/ui/status";
import { STATUS_ABOUT, STATUS_LABEL, STATUS_TONE, STATUSES } from "../meta";

/** Where a thread stands, and changing it (#2532): each status with what it means. */
export function StatusMenu({ status, disabled, onChange }: { status: ThreadStatus; disabled: boolean; onChange: (status: ThreadStatus) => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" disabled={disabled} aria-label={`Status: ${STATUS_LABEL[status]}`}>
          <StatusMark tone={STATUS_TONE[status]} />
          {STATUS_LABEL[status]}
          <ChevronDown aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-72">
        {STATUSES.map((s) => (
          <DropdownMenuItem key={s} onSelect={() => s !== status && onChange(s)} className="items-start">
            <StatusMark tone={STATUS_TONE[s]} className="mt-1" />
            <span className="grid flex-1">
              <span className="font-medium">{STATUS_LABEL[s]}</span>
              <span className="text-xs text-muted-foreground">{STATUS_ABOUT[s]}</span>
            </span>
            {s === status && <><Check aria-hidden className="mt-0.5" /><span className="sr-only">Selected</span></>}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** isStatusEvent reports an event a status change wrote. */
export function isStatusEvent(e: ThreadEvent): boolean {
  return e.event_type === "status_change" || e.event_type === "resolution";
}

/**
 * undoableStatusEvent is the status change the reader may still undo: the
 * last one in the thread, theirs, within STATUS_UNDO_MS, with nothing anyone
 * else added after it. The server checks the same.
 */
export function undoableStatusEvent(events: ThreadEvent[] | undefined, myEmail: string, now: number): ThreadEvent | null {
  if (!events || !myEmail) return null;
  const me = myEmail.toLowerCase();
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i]!;
    const mine = e.author_email.toLowerCase() === me;
    if (isStatusEvent(e)) {
      return mine && now - new Date(e.created_at).getTime() <= STATUS_UNDO_MS ? e : null;
    }
    if (!mine) return null;
  }
  return null;
}
