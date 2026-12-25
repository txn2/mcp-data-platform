import type { RunDetail } from "@/api/automations/run";
import { DocumentCard } from "@/components/ui/document-parts";
import { When } from "@/components/ui/values";

const ENDED: Record<string, string> = {
  retried: "Stopped by a fault of the portal, and started again",
  released: "The server was restarted, and the run started again",
  shed: "Put back, because the server was short of memory",
  lease_expired: "Stopped responding",
  unresponsive: "Stopped responding",
};

/** How each earlier start of the same run ended. A run that worked at once has nothing to tell. */
export function Attempts({ run, admin }: { run: RunDetail; admin: boolean }) {
  const list = run.attempts ?? [];
  if (!list.some((a) => a.outcome !== "finished")) return null;
  return (
    <DocumentCard title="Attempts" sub="It starts again from the beginning. Files that it had written are not written twice.">
      <ol className="grid gap-2">
        {list.map((a) => (
          <li key={`${a.attempt}-${a.ended_at ?? ""}`} className="ml-5 list-decimal pl-1 marker:text-muted-foreground">
            <b className="font-medium">{a.outcome === "finished" ? (run.status === "succeeded" ? "Worked" : "Ended") : (ENDED[a.outcome] ?? "Ended")}</b>
            <div className="text-xs text-muted-foreground wrap-anywhere">
              {a.ended_at && <When at={a.ended_at} />}{a.error && `. ${a.error}`}{admin && a.worker && `. On ${a.worker}`}
            </div>
          </li>
        ))}
      </ol>
    </DocumentCard>
  );
}
