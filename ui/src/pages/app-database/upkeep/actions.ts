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
  { command: "analyze", label: "Count what the tables hold", known: "ANALYZE", text: "The database uses the numbers to find the fastest way for a query. Do this after many rows were added or changed." },
  { command: "vacuum", label: "Clean up dead rows", known: "VACUUM", text: "The room of changed and deleted rows is used for new ones. It also counts what the tables hold. The files do not become smaller." },
  { command: "reindex", label: "Build the indexes again", known: "REINDEX CONCURRENTLY", text: "For indexes that have grown large. An index that cannot be used is left out: that needs a migration.", needsTable: true },
  { command: "vacuum_full", label: "Make the table smaller", known: "VACUUM FULL", text: "The table is written again without the free room, and the disk gets the room back.", needsTable: true, locks: true },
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

const LEFT = " An index that cannot be used may have stayed behind. Health shows it.";

const REASONS: Record<string, string> = {
  table_in_use: "The table was in use for more than 5 seconds, so it was not started. Try again later.",
  too_long: "It was not done after 10 minutes, so it was stopped.",
  stopped: "Somebody stopped it before it was done.",
  failed: "The database could not do it. The record of events says why.",
};

/** Why it was not done, and what may be left of it. */
export function sayWhy({ command, reason }: UpkeepDone): string {
  const why = REASONS[reason ?? ""] ?? "It was not done.";
  return command === "reindex" && reason !== "table_in_use" ? `${why}${LEFT}` : why;
}
