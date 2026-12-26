import type { ScannedConnection, ScanResult } from "@/api/admin/hooks/catalogScans";
import type { Tone } from "@/lib/status";
import { plural, sayNumber } from "@/lib/values";
import { sayFound } from "../words";

export const RESULTS: Record<ScanResult, { word: string; tone: Tone; help?: string }> = {
  failed: { word: "Failed", tone: "bad" },
  partly: { word: "Incomplete", tone: "warn", help: "Some items of the connection could not be read" },
  nothing: { word: "No items found", tone: "warn", help: "The scan was successful but found no tables or operations" },
  new: { word: "Not scanned yet", tone: "wait", help: "The connection was added after the last scan" },
  complete: { word: "Complete", tone: "ok" },
};

const FEW = 3;

/** Why the result is not a good one, in a line. `never` is set before the first scan of anything. */
export function sayWhy({ result, unread, error, connection_kind }: ScannedConnection, never: boolean): string {
  if (result === "partly") {
    const more = unread.length - FEW;
    return `${plural(unread.length, "item")} could not be read: ${unread.slice(0, FEW).map((u) => u.path).join(", ")}${more > 0 ? ` and ${more} more` : ""}`;
  }
  if (result === "failed") return error ?? "";
  if (result === "nothing") return connection_kind === "trino" ? "No tables found" : "No API description available";
  if (result === "new") return never ? "No scans have run yet" : "The connection was added after the last scan";
  return "";
}

/** What the column of numbers says of one that has none. */
export function sayNumberFound({ result, found }: ScannedConnection): string | null {
  if (result === "failed") return "Not read";
  if (result === "new") return "None";
  return sayNumber(found);
}

/** What is said when a scan of one connection has ended: "“Warehouse” is scanned: 21 tables and views". */
export function sayScanned(name: string, { result, connection_kind, found, removed, unread }: ScannedConnection): string {
  if (result === "failed") return `The scan of ${name} failed`;
  const gone = removed > 0 ? `, ${sayNumber(removed)} no longer found` : "";
  const missed = unread.length > 0 ? `. ${plural(unread.length, "item")} could not be read.` : "";
  return `${name} was scanned: ${sayFound(connection_kind, found)}${gone}${missed}`;
}
