import { StatusBadge } from "@/components/cards/StatusBadge";

/** CallOutcomeBadge is how an audited call ended: made and answered, made and failed, or held and not made. */
export function CallOutcomeBadge({ success, held, long }: { success: boolean; held?: boolean; long?: boolean }) {
  if (held) return <StatusBadge variant="warning">{long ? "Held, not made" : "HELD"}</StatusBadge>;
  if (success) return <StatusBadge variant="success">{long ? "Success" : "OK"}</StatusBadge>;
  return <StatusBadge variant="error">{long ? "Error" : "ERR"}</StatusBadge>;
}
