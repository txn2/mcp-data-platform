import { resultOf, type RunDetail } from "@/api/automations/run";
import type { Failure, ListedRun } from "@/api/automations/types";
import type { One } from "../page/useOne";

/** The run as the lists have it, so that both say and offer the same. */
export function asListed(run: RunDetail, failure: Failure | undefined, { row, can }: Pick<One, "row" | "can">): ListedRun {
  return {
    id: run.id,
    automation: { id: row.id, name: row.name, display_name: row.display_name, owner: row.owner },
    result: resultOf(run),
    started_by: run.trigger,
    version: run.version,
    created_at: run.created_at,
    started_at: run.started_at,
    finished_at: run.finished_at,
    duration_ms: run.duration_ms,
    files: run.outputs?.length,
    failure,
    note: run.looked_note,
    looked_at: run.looked_at,
    looked_by: run.looked_by,
    attention: run.status === "failed" && !run.looked_at,
    can_open: true,
    can_change: can,
    progress: run.progress,
    request_id: run.request_id,
    stopping: run.cancel_requested,
    environment: run.environment,
  };
}
