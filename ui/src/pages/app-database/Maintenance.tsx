import { useTestDatabases } from "@/api/admin/hooks";
import { cn } from "@/lib/utils";
import type { DatabaseProps } from "./Health";
import { TestDatabasesCard } from "./upkeep/TestDatabases";
import { UpkeepCard } from "./upkeep/Upkeep";

/** Keeping the tables of an application database quick, and what tests left on its server (#3469). */
export function Maintenance({ connection, asked, onAsk }: DatabaseProps) {
  // Nobody can test an automation then, so on a small screen it comes before the rest.
  const stopped = useTestDatabases(connection.name).data?.stopped;
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,7fr)_minmax(0,5fr)]">
      <UpkeepCard name={connection.name} table={asked.get("table")} onTable={(table) => onAsk({ table: table ?? undefined })} />
      <div className={cn("min-w-0", stopped && "max-lg:order-first")}><TestDatabasesCard name={connection.name} canDelete={connection.can_change} /></div>
    </div>
  );
}
