import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { HANDLERS } from "./keys";
import type { HandlerType, NamedAutomation } from "./types";

// Everything that starts automations, for administrators (#3402).

export type HandlerState = "on" | "off" | "cannot_start" | "missed";

export interface ListedHandler {
  id: string;
  type: HandlerType;
  automation: NamedAutomation & { owner: string };
  state: HandlerState;
  /** Why it cannot start its automation, or why events started nothing. */
  reason?: string;
  /** What started nothing in the last 7 days. */
  missed?: { count: number; last_at: string };
  can_turn_off: boolean;
  runs_on_resume?: boolean;
  added_at?: string;
  cron_spec?: string;
  timezone?: string;
  ends_on?: string;
  endpoint?: string;
  /** A webhook source, the name of a file, or a connection. */
  source?: string;
  operations?: string[];
  task?: string;
  file_gone?: boolean;
}

export const useHandlers = (state: ListState, enabled = true) => useServerList<ListedHandler>({ queryKey: HANDLERS, path: "/handlers/list", state, people: ["owner"], admin: true, enabled });
