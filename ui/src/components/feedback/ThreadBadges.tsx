import { StatusMark } from "@/components/ui/status";
import type { ThreadKind, ThreadStatus } from "@/api/portal/types";
import { cn } from "@/lib/utils";
import { KIND_LABEL, STATUS_LABEL, STATUS_TONE } from "./meta";

// What a thread is and where it stands, said the same way in the panel, the
// activity feed and the thread itself.

export function ThreadKindBadge({ kind }: { kind: ThreadKind }) {
  return <b className="font-semibold">{KIND_LABEL[kind]}</b>;
}

export function ThreadStatusBadge({ status, className }: { status: ThreadStatus; className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1.25 whitespace-nowrap", className)}>
      <StatusMark tone={STATUS_TONE[status]} />{STATUS_LABEL[status]}
    </span>
  );
}
