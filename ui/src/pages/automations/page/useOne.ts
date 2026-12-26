import { useAutomation } from "@/api/automations/list";
import { useFull, type FullAutomation } from "@/api/automations/one";
import type { ListedAutomation } from "@/api/automations/types";
import { useAuthStore } from "@/stores/auth";
import { useMayWrite } from "../parts/useMayWrite";
import { usePeople } from "../parts/useYou";
import type { Base, Part } from "../routes";
import type { Navigate } from "../words";

/** What every part of an automation's page is given. */
export interface One {
  id: string;
  /** As the lists have it: what starts it, its last run and its next. */
  row: ListedAutomation;
  /** Its code and the questions of a run. */
  full: FullAutomation;
  /** The owner and administrators may change it, run it and see its runs. */
  can: boolean;
  /** They may also change its code, names and handlers: this needs a right of their persona. */
  writes: boolean;
  /** The reader may make automations of their own. */
  writer: boolean;
  admin: boolean;
  base: Base;
  go: Navigate;
  /** The address with its query, for a part that keeps something in it. */
  currentPath: string;
  nameOf: (email: string) => string;
  /** The window that is open over the page. */
  ask: (over: Over) => void;
  open: (part?: Part) => void;
}

export type Over = "run" | "stop" | "again" | "rename" | "project" | "copy" | "owner" | "off" | "delete" | null;

const NONE = 404;

/** The automation, or why there is none to show. */
export function useOne(id: string) {
  const row = useAutomation(id);
  const full = useFull(id);
  const admin = useAuthStore((s) => s.isAdmin());
  const writer = useMayWrite();
  const nameOf = usePeople([row.data?.owner]);
  const error = full.error ?? row.error;
  const missing = (error as { status?: number } | null)?.status === NONE || row.data === null;
  const again = () => void Promise.all([row.refetch(), full.refetch()]);
  return { row: row.data ?? undefined, full: full.data, admin, writer, nameOf, missing, failed: Boolean(error), again };
}
