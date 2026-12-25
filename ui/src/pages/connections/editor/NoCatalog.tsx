import type { Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { Note } from "@/components/ui/say";
import { textOf } from "./config";

/**
 * What an API connection lacks without a catalog. The warnings of the server's answer say it for programs, with routes to call;
 * the other thing they name, a setting that nothing reads, has its own card.
 */
export function NoCatalog({ kind, config }: { kind: ConnectionKind; config: Config }) {
  if (kind !== "api" || textOf(config, "catalog_id").trim()) return null;
  return <Note title="No API catalog is chosen.">Calls that name a path work. Without a catalog, people and assistants find none of its operations.</Note>;
}
