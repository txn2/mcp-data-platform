import { Database, Table2 } from "lucide-react";

import { useDatabases, type DatabaseChoice } from "@/api/applications/list";
import type { PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";

// The databases an application can keep its tables in, and their schemas, for
// the fields that choose one.

export function useDatabaseSource(on: boolean): { source: PickSource; databases: DatabaseChoice[]; none: boolean } {
  const { data, isError, refetch } = useDatabases(on);
  const databases = data ?? [];
  const source: PickSource = {
    word: ["database", "databases"], placeholder: "Search databases", loading: !data && !isError, failed: isError, onRetry: () => void refetch(),
    items: databases.map((d) => ({ id: d.connection, name: d.connection, detail: d.description || plural(d.schemas?.length ?? 0, "schema"), reason: d.problem, icon: Database })),
  };
  return { source, databases, none: data !== undefined && databases.length === 0 };
}

/** The schemas of one database. One that another application uses cannot be chosen. */
export const schemaSource = (database: DatabaseChoice | undefined): PickSource => ({
  word: ["schema", "schemas"], placeholder: "Search schemas", whenEmpty: "This database has no schema yet. Create a new one.",
  items: (database?.schemas ?? []).map((s) => ({ id: s.name, name: s.name, icon: Table2, reason: s.held_by ? `Used by the application ${s.held_by}` : undefined })),
});
