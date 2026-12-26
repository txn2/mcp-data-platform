import type { ScannedConnection, ScanResult } from "@/api/admin/hooks/catalogScans";
import type { Tone } from "@/lib/status";
import { plural, sayNumber } from "@/lib/values";
import { sayFound } from "../words";

export const RESULTS: Record<ScanResult, { word: string; tone: Tone; help?: string }> = {
  failed: { word: "Failed", tone: "bad" },
  partly: { word: "Partly read", tone: "warn", help: "Some parts of the connection did not answer" },
  nothing: { word: "Nothing found", tone: "warn", help: "The scan finished, but found no tables or operations" },
  new: { word: "Not scanned yet", tone: "wait", help: "It was added after the last scan" },
  complete: { word: "Complete", tone: "ok" },
};

const FEW = 3;

/** Why the result is not a good one, in a line. `never` is set before the first scan of anything. */
export function sayWhy({ result, unread, error, connection_kind }: ScannedConnection, never: boolean): string {
  if (result === "partly") {
    const more = unread.length - FEW;
    return `${plural(unread.length, "part")} could not be read: ${unread.slice(0, FEW).map((u) => u.path).join(", ")}${more > 0 ? ` and ${more} more` : ""}`;
  }
  if (result === "failed") return error ?? "";
  if (result === "nothing") return connection_kind === "trino" ? "It has no tables" : "No description of its operations is stored";
  if (result === "new") return never ? "No scan has run yet" : "It was added after the last scan";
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
  if (result === "failed") return `${name} was scanned again and failed`;
  const gone = removed > 0 ? `, ${sayNumber(removed)} no longer found` : "";
  const missed = unread.length > 0 ? `. ${plural(unread.length, "part")} could not be read.` : "";
  return `${name} is scanned: ${sayFound(connection_kind, found)}${gone}${missed}`;
}
