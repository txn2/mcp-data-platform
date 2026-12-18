import type { EffectiveConnection } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";

// StatementLimitsCard is how long one statement may run on an application
// database and how many rows it may return, and whether each is set on the
// connection or is the default (#3165). A connection this server does not
// serve yet reports neither, and has no card.
export function StatementLimitsCard({ connection }: { connection: EffectiveConnection }) {
  const { statement_timeout_seconds: seconds, max_rows: rows } = connection;
  if (seconds === undefined || rows === undefined) return null;
  return (
    <SectionCard title="Statement limits">
      <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Limit
          label="Longest statement"
          value={duration(seconds)}
          source={
            connection.statement_timeout_source === "connection"
              ? "Statement timeout on this connection"
              : "Default. Change it with Statement timeout."
          }
        />
        <Limit
          label="Most rows in one result"
          value={rows.toLocaleString("en-US")}
          source={connection.max_rows_source === "connection" ? "Row cap on this connection" : "Default"}
        />
      </dl>
      <p className="mt-3 text-xs text-muted-foreground">
        A script can ask for less with <code>timeout_seconds</code>. Asking for more runs under
        this limit, and the answer says so.
      </p>
    </SectionCard>
  );
}

function Limit({ label, value, source }: { label: string; value: string; source: string }) {
  return (
    <div>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-base font-semibold">{value}</dd>
      <dd className="mt-0.5 text-xs text-muted-foreground">{source}</dd>
    </div>
  );
}

// duration is seconds as a person reads it: whole minutes, or seconds.
function duration(seconds: number): string {
  const minutes = seconds >= 60 && seconds % 60 === 0;
  const n = minutes ? seconds / 60 : seconds;
  return `${n} ${minutes ? "minute" : "second"}${n === 1 ? "" : "s"}`;
}
