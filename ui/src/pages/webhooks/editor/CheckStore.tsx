import { CircleCheck } from "lucide-react";

import { useCheckStore } from "@/api/admin/hooks/webhookEditor";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";

/** Finds out whether a connection can keep events before the source is saved: test tables are made and removed again. */
export function CheckStore({ connection }: { connection: string }) {
  const { mutate, data, error, isPending } = useCheckStore();
  return (
    <div className="grid justify-items-start gap-2">
      <Button type="button" variant="link" className="px-0" busy={isPending && "Creating test tables…"} onClick={() => mutate(connection)}>{data || error ? "Check again" : "Check event storage"}</Button>
      <div role="status" className="empty:hidden">
        {data?.works && <p className="flex gap-1.5"><CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" />Events can be stored. The test tables were deleted.</p>}
        {data?.works === false && <Note tone="error" title="Events cannot be stored.">{data.why}{data.details && <p className="mt-1 font-mono text-xs wrap-anywhere">{data.details}</p>}</Note>}
        {error && <Note tone="error" title="The check could not be completed.">{error.message}</Note>}
      </div>
    </div>
  );
}
