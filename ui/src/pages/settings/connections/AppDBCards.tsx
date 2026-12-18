import type { EffectiveConnection } from "@/api/admin/types";
import { AppDBConsoleCard } from "./AppDBConsoleCard";
import { AppDBDriftCard } from "./AppDBDriftCard";
import { AppDBHealthCard } from "./AppDBHealthCard";
import { AppDBMaintenanceCard } from "./AppDBMaintenanceCard";
import { AppDBMigrationsCard } from "./AppDBMigrationsCard";
import { StatementLimitsCard } from "./StatementLimitsCard";
import { TestDatabasesCard } from "./TestDatabasesCard";

// AppDBCards are an application database's own sections on its connection
// page: the limits its statements run under (#3165), its migrations (#2404),
// what changed outside them, its health, its test databases, maintenance and
// the console.
export function AppDBCards({
  connection,
  readOnly,
}: {
  connection: EffectiveConnection;
  readOnly: boolean;
}) {
  return (
    <>
      <StatementLimitsCard connection={connection} />
      <AppDBMigrationsCard connectionName={connection.name} />
      <AppDBDriftCard connectionName={connection.name} />
      <AppDBHealthCard connectionName={connection.name} />
      <TestDatabasesCard connectionName={connection.name} readOnly={readOnly} />
      <AppDBMaintenanceCard connectionName={connection.name} />
      <AppDBConsoleCard connectionName={connection.name} />
    </>
  );
}
