import { useMemo, useRef, useState } from "react";
import { RefreshCw, Server, Settings } from "lucide-react";

import { useStorageReport } from "@/api/admin/hooks/storage";
import type { StorageReport } from "@/api/admin/types";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { sayHour } from "@/lib/values";
import { Answer } from "./Answer";
import { Files } from "./Files";
import { Places } from "./Places";
import { placesOf } from "./stores";
import { Tables } from "./Tables";
import { SETTINGS } from "./words";

const NOT_THERE = 404;

function Report({ report, go, onAgain }: { report: StorageReport; go: (path: string) => void; onAgain: () => void }) {
  const [opened, setOpened] = useState("");
  const tables = useRef<HTMLDivElement>(null);
  const places = useMemo(() => placesOf(report), [report]);
  if (places.length === 0) return <Say icon={Server} title="Nothing was measured yet" actions={<Button type="button" onClick={onAgain}>Read again</Button>}>The platform measures its storage every 15 minutes.</Say>;
  const toTables = () => {
    tables.current?.focus({ preventScroll: true });
    tables.current?.scrollIntoView?.({ block: "start" });
  };
  return (
    <>
      <Answer places={places} onHistory={setOpened} onTables={toTables} go={go} />
      <Places places={places} opened={opened} onOpen={setOpened} go={go} />
      <Tables ref={tables} database={report.database} />
      <Files report={report} go={go} />
    </>
  );
}

/** Before there are numbers, or in their place. */
function Opening({ error, onRetry }: { error: { status?: number } | null; onRetry: () => void }) {
  if (error?.status === NOT_THERE) return <Say icon={Server} title="Storage is not measured on this server">It has no database. Its settings come from the configuration file.</Say>;
  if (error) return <NotLoaded what="This page" still="The platform still works." onRetry={onRetry} />;
  return <div role="status"><span className="sr-only">Loading the storage</span><Card className="px-3.5 py-3"><LoadingRows rows={8} /></Card></div>;
}

/** Whether a place where the platform stores data is getting full, which, and when (#3448). */
export function StoragePage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const { data, dataUpdatedAt, error, refetch } = useStorageReport();
  const [reading, setReading] = useState(false);
  const again = async () => {
    setReading(true);
    const { isError } = await refetch();
    setReading(false);
    toast({ text: isError ? "It could not be read. The numbers are from before." : "The numbers are up to date" });
  };
  const failed = error as { status?: number } | null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader
        title="Storage"
        subtitle={data && `Read at ${sayHour(new Date(dataUpdatedAt))}`}
        actions={failed?.status !== NOT_THERE && (
          <>
            {data && <Button type="button" variant="outline" busy={reading && "Reading…"} onClick={() => void again()}><RefreshCw aria-hidden />Read again</Button>}
            <Button type="button" variant="outline" onClick={() => onNavigate(SETTINGS)}><Settings aria-hidden />Storage settings</Button>
          </>
        )}
      />
      {data ? <Report report={data} go={onNavigate} onAgain={() => void again()} /> : <Opening error={failed} onRetry={() => void refetch()} />}
    </div>
  );
}
