import type { ConnectionHandler, ScriptParam } from "@/api/admin/hooks/connectionHandlers";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import type { HandlersOf, OfHandler } from "@/api/automations/of";
import type { Param } from "@/api/automations/one";
import type { Versions } from "@/pages/connections/handlers/HandlerSheet";
import type { One } from "../../page/useOne";
import { isOnCalls } from "../handlerWords";

// What the form of a policy, a transform or a watch starts from (#3414). Its
// fields are the ones that the page of a connection has.

/** The handler as the fields read it. */
export const asOnConnection = (h: OfHandler, automation: string): ConnectionHandler =>
  ({ timeout_ms: 2000, on_failure: "", items_path: "", order: 0, contract: "", ...h, conditions: h.conditions ?? [], script_id: automation }) as unknown as ConnectionHandler;

export const asParams = (params: Param[] = []): ScriptParam[] => params.map((p) => ({ ...p, required: p.required === true }));

/** A connection of which nothing is known but its name. */
export const unknownConnection = (name: string): ListedConnection => ({ id: `mcp/${name}`, kind: "mcp", name, state: "unknown", problems: [], needs_attention: false, tools: 0, set_in: "portal", can_change: false });

/** Which version works on calls, and the newest one. A version is approved for all of them at once. */
export function versionsOf({ row }: One, { handlers }: HandlersOf): Versions {
  const other = handlers.find((h) => isOnCalls(h.type));
  return { runs: other?.running_version ?? 0, newest: row.version };
}

/** What is wrong with a name that has a *, or "". */
export function patternProblem(name: string): string {
  if (/[\s"“”]/.test(name)) return "A name of a connection has no spaces and no quotes.";
  return "";
}
