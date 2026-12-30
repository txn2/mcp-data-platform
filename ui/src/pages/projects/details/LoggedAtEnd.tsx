import { Download } from "lucide-react";

import { type useLogged } from "@/api/portal/hooks/logs";
import { sayEntries } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { useReportFile } from "../reports/useReportFile";

/** What is recorded in the project and goes with it, each log with a file of it to keep (#3712). */
export function LoggedAtEnd({ project, read }: { project: string; read: ReturnType<typeof useLogged> }) {
  const { busy, save } = useReportFile();
  if (read.isPending) return read.isFetching && <Loading label="Counting the entries"><span /></Loading>;
  if (!read.data) return <NotLoaded small what="The entries recorded in this project" still="They are deleted with the project." onRetry={() => void read.refetch()} />;
  const held = read.data.logs.filter((l) => l.count > 0);
  if (held.length === 0) return null;
  return (
    <div className="grid gap-1.5">
      <b id="logged-at-end">Entries deleted with the project</b>
      <ul aria-labelledby="logged-at-end" className="grid divide-y rounded-md border px-3">
        {held.map((l) => (
          <li key={l.log} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-1.5">
            <span className="min-w-0 wrap-anywhere">{l.label}: {[sayEntries(l.count), ...l.totals.map((t) => t.text)].join(", ")}</span>
            <Button type="button" variant="outline" aria-label={`Download CSV of ${l.label}`} busy={busy === l.log && "Downloading…"} disabled={busy !== "" && busy !== l.log} onClick={() => void save({ log: l.log, project }, l.label)}><Download aria-hidden />Download CSV</Button>
          </li>
        ))}
      </ul>
    </div>
  );
}
