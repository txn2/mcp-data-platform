import { useRemoveTestDatabases, useTestDatabases, type TestLeftovers } from "@/api/admin/hooks";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { agoText } from "@/pages/scripts/listingFormat";
import { bytes, plural } from "./health/healthFormat";

// TestDatabasesCard is the databases script tests made on an application
// database's server and could not remove (#2937): how many there are, why, and
// removing them now. At the limit, tests stop rather than leave more.

/** How many leftovers are named; the rest are counted. */
const NAMED = 3;

export function TestDatabasesCard({ connectionName, readOnly }: { connectionName: string; readOnly: boolean }) {
  const { data, error } = useTestDatabases(connectionName);
  const remove = useRemoveTestDatabases(connectionName);
  return (
    <SectionCard
      title={
        <span className="flex flex-wrap items-center gap-2">
          Test databases
          {data && <State left={data} />}
        </span>
      }
      data-testid="test-databases"
      action={
        !readOnly &&
        !!data?.databases.length && (
          <Button size="sm" variant="outline" disabled={remove.isPending} onClick={() => remove.mutate()}>
            {remove.isPending ? "Removing…" : "Remove now"}
          </Button>
        )
      }
    >
      <div className="space-y-3 text-sm">
        {error && <Problem text={`The test databases could not be read. ${error.message}`} />}
        {remove.error && <Problem text={remove.error.message} />}
        {data && <Server left={data} connectionName={connectionName} />}
      </div>
    </SectionCard>
  );
}

function Problem({ text }: { text: string }) {
  return (
    <Alert variant="destructive">
      <AlertDescription>{text}</AlertDescription>
    </Alert>
  );
}

function Server({ left, connectionName }: { left: TestLeftovers; connectionName: string }) {
  return (
    <>
      {left.databases.length === 0 ? <NoneLeft left={left} /> : <Leftovers left={left} />}
      {left.connection !== connectionName && (
        <p className="text-xs text-muted-foreground">Tests of this connection use the server of {left.connection}.</p>
      )}
    </>
  );
}

function State({ left }: { left: TestLeftovers }) {
  if (left.stopped) return <Badge variant="danger">Tests stopped</Badge>;
  if (left.databases.length > 0) return <Badge variant="warning">Needs attention</Badge>;
  return <Badge variant="success">Healthy</Badge>;
}

function NoneLeft({ left }: { left: TestLeftovers }) {
  return (
    <>
      <p className="text-muted-foreground">A script test makes a database on this server and removes it when the test ends.</p>
      <p>None left over. Tests stop when {left.limit} are.</p>
    </>
  );
}

function Leftovers({ left }: { left: TestLeftovers }) {
  const all = left.databases;
  const more = all.length - NAMED;
  return (
    <>
      <Alert variant={left.stopped ? "destructive" : "warning"} data-testid="test-databases-alert">
        <AlertTitle>
          {left.stopped ? "Script tests on this server are refused." : `${plural(all.length, "test database")} could not be removed.`}
        </AlertTitle>
        <AlertDescription>
          <p>
            {left.stopped
              ? `${plural(all.length, "test database")} are left over, and the limit is ${left.limit}. Tests start again when there are fewer.`
              : `Tests stop when there are ${left.limit}.`}
          </p>
          {left.error && <p className="break-words">{left.error}</p>}
        </AlertDescription>
      </Alert>
      <ul className="divide-y rounded-md border">
        {all.slice(0, NAMED).map((d) => (
          <li key={d.name} className="flex flex-wrap items-center gap-2 px-3 py-2">
            <code className="min-w-0 font-mono text-xs break-all">{d.name}</code>
            <span className="ml-auto text-xs text-muted-foreground">
              {bytes(d.size_bytes)}, made {agoText(d.created_at)}
              {d.half_removed && ", half removed"}
            </span>
          </li>
        ))}
        {more > 0 && (
          <li className="px-3 py-2 text-xs text-muted-foreground">
            and {more} more, {bytes(all.reduce((sum, d) => sum + d.size_bytes, 0))} in all
          </li>
        )}
      </ul>
      <p className="text-xs text-muted-foreground">
        {left.tried_at && `Last tried ${agoText(left.tried_at)}. `}Tried again every {plural(Math.round(left.every_seconds / 60), "minute")}.
      </p>
    </>
  );
}
