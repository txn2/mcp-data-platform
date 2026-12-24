import type { AuditEvent } from "@/api/admin/types";

// What a person reads of one recorded call (#3303).

/** The names of what tools are commonly sent. Anything else is shown under its own. */
const NAMES: Record<string, string> = {
  sql: "Query",
  connection: "Connection",
  limit: "At most",
  name: "Name",
  content_type: "Kind",
  summary: "Description",
  method: "Method",
  path: "Address",
  body: "Content",
  bucket: "Store",
  key: "File",
};

/** Longer than this, names and values are no easier than the text itself. */
const PLAIN_LINES = 60;

export interface Sent {
  label: string;
  /** As written, when it is text or a number. */
  text: string;
  /** On its own lines, in the letters of code. */
  block: boolean;
}

const labelOf = (key: string, value: unknown) => (key === "query" ? (typeof value === "string" ? "Search for" : "Details") : (NAMES[key] ?? key));

/** What was sent, by name. The connection is left out where the record names it already. */
export function sentByName(sent: Record<string, unknown>, connection?: string): Sent[] {
  return Object.entries(sent)
    .filter(([key]) => !(key === "connection" && connection))
    .map(([key, value]) => {
      const code = typeof value === "object" && value !== null;
      const text = code ? JSON.stringify(value, null, 2) : String(value);
      return { label: labelOf(key, value), text, block: code || text.includes("\n") };
    });
}

export const asJson = (sent: Record<string, unknown>): string => JSON.stringify(sent, null, 2);

/** Whether it is short enough to be read as names and values. */
export const readsByName = (sent: Record<string, unknown>): boolean => asJson(sent).split("\n").length <= PLAIN_LINES;

/** The part people copy: the query when there is one, else everything. */
export function toCopy(sent: Record<string, unknown>): { text: string; what: "query" | "" } {
  return typeof sent.sql === "string" ? { text: sent.sql, what: "query" } : { text: asJson(sent), what: "" };
}

/** The first lines of a long text, and how many there are. */
export function firstLines(text: string, limit: number): { shown: string; count: number; cut: boolean } {
  const lines = text.split("\n");
  const cut = lines.length > limit;
  return { shown: cut ? lines.slice(0, limit).join("\n") : text, count: lines.length, cut };
}

export type Ending = "done" | "failed" | "refused" | "waiting" | "planned";

const REFUSED = ["authorization_denied", "search_required"];

/** How a recorded call ended. A call held for a person, or only planned, ran nothing. */
export function endingOf({ success, error_category: why = "" }: Pick<AuditEvent, "success" | "error_category">): Ending {
  if (why === "input_required") return "waiting";
  if (why === "planned") return "planned";
  if (success) return "done";
  return REFUSED.includes(why) ? "refused" : "failed";
}
