import type { ConnectionUse, ConnectionUses, UseKind } from "@/api/admin/hooks/connectionPage";
import { plural } from "@/lib/values";

// What uses a connection, in words.

const USES: Record<UseKind, string> = {
  automation: "Automation",
  endpoint: "Endpoint",
  handler: "Handler",
  prompt: "Prompt",
  webhook_source: "Webhook",
  table: "Table",
  enrichment_rule: "Enrichment rule",
  application: "Application",
};

function doing({ reads, writes }: ConnectionUse): string {
  if (reads && writes) return "Reads and writes";
  if (writes) return "Writes";
  return reads ? "Reads" : "";
}

const FEW = 4;

/** "Automation. listOrders, getOrder" */
export function sayUse(use: ConnectionUse): string {
  const some = use.operations.slice(0, FEW).join(", ");
  const rest = use.operations.length - FEW;
  return [USES[use.kind], some ? `${some}${rest > 0 ? ` and ${rest} more` : ""}` : doing(use)].filter(Boolean).join(". ");
}

/** "and 2 prompts of other people that you cannot see" */
export const sayHidden = ({ hidden }: ConnectionUses): string => (hidden > 0 ? `${plural(hidden, "prompt")} of other people, which you cannot see` : "");
