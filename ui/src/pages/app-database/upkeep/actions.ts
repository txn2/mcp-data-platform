import type { UpkeepCommand, UpkeepDone } from "@/api/appdb/upkeep";

// What can be done to the tables of an application database (#3469).

export interface Action {
  command: UpkeepCommand;
  label: string;
  /** What PostgreSQL calls it. */
  known: string;
  text: string;
  needsTable?: boolean;
  /** Nobody can use the table meanwhile. */
  locks?: boolean;
}

export const ACTIONS: Action[] = [
  { command: "analyze", label: "Update statistics", known: "ANALYZE", text: "Updates the statistics that the database uses to plan queries. Run this after many rows were added or changed." },
  { command: "vacuum", label: "Remove dead rows", known: "VACUUM", text: "Makes the space of changed and deleted rows available for new rows, and updates the statistics. The files do not become smaller." },
  { command: "reindex", label: "Rebuild indexes", known: "REINDEX CONCURRENTLY", text: "For indexes that have become large. Invalid indexes are skipped and need a migration.", needsTable: true },
  { command: "vacuum_full", label: "Shrink table", known: "VACUUM FULL", text: "Rewrites the table without unused space and returns the space to the disk.", needsTable: true, locks: true },
];

export const actionOf = (command: UpkeepCommand): Action => ACTIONS.find((a) => a.command === command)!;

/** The action behind the statement of a process that runs now. */
export function actionIn(statement: string): Action | undefined {
  const text = statement.trim().toUpperCase();
  if (text.startsWith("REINDEX")) return actionOf("reindex");
  if (text.startsWith("ANALYZE")) return actionOf("analyze");
  if (!text.startsWith("VACUUM")) return undefined;
  return actionOf(/^VACUUM\s*(\([^)]*\bFULL\b|FULL\b)/.test(text) ? "vacuum_full" : "vacuum");
}

const LEFT = " An invalid index may remain. It is then listed under Health.";

const REASONS: Record<string, string> = {
  table_in_use: "The table was in use for more than 5 seconds, so the operation was not started. Try again later.",
  too_long: "The operation was stopped after 10 minutes.",
  stopped: "The operation was stopped by a person.",
  failed: "The operation failed. See Events for the reason.",
};

/** Why it was not done, and what may be left of it. */
export function sayWhy({ command, reason }: UpkeepDone): string {
  const why = REASONS[reason ?? ""] ?? "The operation was not completed.";
  return command === "reindex" && reason !== "table_in_use" ? `${why}${LEFT}` : why;
}
