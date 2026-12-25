import { Check, RefreshCw } from "lucide-react";

import { useCheckNow, useHealth, type Health as Report } from "@/api/appdb/health";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { Part } from "./Part";
import { Button } from "@/components/ui/button";
import { Loading, Say } from "@/components/ui/say";
import { IN_LINE } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import { pageOf } from "@/pages/connections/words";
import { AlertsCard } from "./health/Alerts";
import { fineOf, sayFinding, sectionName, sortFindings } from "./health/sayFindings";
import { FindingsCard, UnreadPart } from "./health/Findings";
import { HealthChart, HealthFigures } from "./health/Numbers";
import { QueriesCard } from "./health/Queries";
import { TablesCard } from "./health/TablesCard";
import { StateCard } from "./StateCard";

export interface DatabaseProps {
  connection: ListedConnection;
  go: (path: string) => void;
  /** What stands behind the address of the part, such as the schema or the table. */
  asked: URLSearchParams;
  /** Changes it in place. */
  onAsk: (change: Record<string, string | undefined>) => void;
}

function titleOf({ status, errors }: Report, attention: number): string {
  if (attention === 0) return errors?.length ? "Nothing else needs attention" : "Nothing needs attention";
  const count = attention === 1 ? "1 thing needs" : `${sayCount(attention)} things need`;
  return status === "critical" ? `The database is in trouble: ${count} attention` : `${count} attention`;
}

const TONES = { healthy: "ok", warning: "warn", critical: "bad" } as const;

function noteOf(health: Report, attention: number): string {
  if (health.server.tables === 0) return "The database has no tables yet.";
  const errors = health.errors ?? [];
  if (errors.length > 0) return `${sectionName(errors[0]!.section)} could not be checked.`;
  return attention === 0 ? "All numbers are below the limits of the alerts." : "";
}

function State({ name, health }: { name: string; health: Report }) {
  const check = useCheckNow(name);
  const { attention } = sortFindings(health);
  const run = () => check.mutate(undefined, {
    onSuccess: () => toast({ text: "Checked. The numbers are up to date." }),
    onError: () => toast({ text: "The database did not answer. The numbers are from before." }),
  });
  const { version, in_recovery: copy } = health.server;
  return (
    <StateCard
      tone={attention.length ? TONES[health.status] : "ok"}
      title={titleOf(health, attention.length)}
      actions={<Button variant="outline" onClick={run} disabled={check.isPending}><RefreshCw aria-hidden className={check.isPending ? "animate-spin motion-reduce:animate-none" : undefined} />{check.isPending ? "Checking" : "Check now"}</Button>}
    >
      {attention.length > 0 && <p className="text-foreground">{attention.length > 1 && "Most urgent: "}{sayFinding(attention[0]!, health).title}.</p>}
      <p>PostgreSQL {version}{copy && ", a copy that only reads"}. Checked <When at={health.generated_at} className={IN_LINE} />. {noteOf(health, attention.length)}</p>
    </StateCard>
  );
}

function FineCard({ health }: { health: Report }) {
  const fine = fineOf(health);
  if (fine.length === 0) return null;
  return (
    <Part title="Checked and fine">
      <ul className="grid gap-x-4 gap-y-1.5 sm:grid-cols-2">{fine.map((text) => <li key={text} className="flex gap-2"><Check aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" />{text}</li>)}</ul>
    </Part>
  );
}

function Whole({ connection, health, go }: Pick<DatabaseProps, "connection" | "go"> & { health: Report }) {
  const { name } = connection;
  const { attention, look } = sortFindings(health);
  const props = { name, health, go, partOf: (part: string) => pageOf(connection, part) };
  const failed = new Set((health.errors ?? []).map((e) => e.section));
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <State name={name} health={health} />
      {(health.errors ?? []).map((e) => <UnreadPart key={`${e.section}/${e.error}`} what={sectionName(e.section)} error={e.error} />)}
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,7fr)_minmax(0,5fr)] lg:grid-rows-[auto_auto_1fr]">
        <div className="min-w-0 empty:hidden"><FindingsCard {...props} title="Needs attention" findings={attention} /></div>
        <div className="min-w-0 lg:col-span-2 lg:row-start-1"><HealthFigures name={name} health={health} /></div>
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3 lg:col-start-1">
          <FindingsCard {...props} title="Worth a look" findings={look} />
          <FineCard health={health} />
          <AlertsCard extensions={health.extensions} go={go} />
        </div>
        <div className="min-w-0 lg:col-start-2 lg:row-span-2 lg:row-start-2"><HealthChart name={name} /></div>
      </div>
      {!failed.has("statements") && <QueriesCard statements={health.statements} />}
      {!failed.has("tables") && <TablesCard name={name} />}
    </div>
  );
}

/** How an application database is doing: what needs attention first, then the numbers (#3467). */
export function Health(props: DatabaseProps) {
  const health = useHealth(props.connection.name);
  if (health.data) return <Whole {...props} health={health.data} />;
  if (!health.isError) return <Loading />;
  return (
    <Say
      error
      title="The database could not be checked"
      actions={<Button onClick={() => void health.refetch()} disabled={health.isFetching}><RefreshCw aria-hidden />{health.isFetching ? "Checking" : "Check again"}</Button>}
    >
      It did not answer in time. The applications that use it may have the same problem.
    </Say>
  );
}
