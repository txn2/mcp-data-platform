import { CircleHelp, Database, EyeOff, Plug, Table2 } from "lucide-react";

import { findParts, findScanned, nameId, type CatalogPart, type ConnectionName, type ScannedConnection } from "@/api/admin/hooks/catalogScans";
import type { PickItem, PickSource } from "@/lib/picker";
import { kindWord, sayFound } from "../words";
import { holdsMany, isUnder, levelWord, readEntry } from "./entries";

export const connectionItem = (row: ScannedConnection): PickItem => ({
  id: nameId(row),
  name: row.connection,
  detail: `${kindWord(row.connection_kind)}, ${row.result === "new" ? "not scanned yet" : sayFound(row.connection_kind, row.found)}`,
  icon: Plug,
});

/** The connections that can be scanned. `seen` is told each one, since the form needs to know its type. */
export const connectionSource = (seen: (rows: ScannedConnection[]) => void): PickSource => ({
  word: ["connection", "connections"],
  placeholder: "Search connections",
  search: async (text, signal) => {
    const { items, total } = await findScanned(text, signal);
    seen(items);
    return { items: items.map(connectionItem), total };
  },
});

const GROUPS: Record<string, string> = { catalog: "Catalogs", schema: "Schemas", table: "Tables and views", operation: "Operations", description: "Descriptions", query: "Queries", mutation: "Mutations" };
const iconOf = (level: string) => (level === "table" ? Table2 : level === "catalog" || level === "schema" ? Database : Plug);

/** Why a part cannot be chosen: the settings leave it out already. */
function whyNot(kind: string, entry: string, out: string[]): string | undefined {
  const by = out.find((o) => isUnder(kind, entry, o));
  if (by === undefined) return undefined;
  return by === entry ? "Already excluded" : `Already excluded with ${by}`;
}

function partItem(kind: string, part: CatalogPart, out: string[]): PickItem {
  const word = levelWord(part.level);
  return { id: part.entry, name: part.entry, detail: holdsMany(part) ? `${word}, ${sayFound(kind, part.found)}` : word, group: GROUPS[part.level] ?? "Groups", icon: iconOf(part.level), reason: whyNot(kind, part.entry, out) };
}

interface Of {
  connection: ConnectionName;
  /** What is left out already. */
  out: string[];
  scanned: boolean;
  /** Told what a search found, for the numbers under the field. */
  seen: (parts: CatalogPart[]) => void;
}

/** What the last scan found on one connection. A name that it did not find can be typed. */
export const partSource = ({ connection, out, scanned, seen }: Of): PickSource => ({
  word: ["part", "parts"],
  placeholder: "Search, or enter a name",
  oneWord: true,
  whenEmpty: scanned ? "The last scan found no items here. Enter a name." : "This connection has not been scanned yet. Enter a name.",
  search: async (text, signal) => {
    const { items, total } = await findParts(connection, text, signal);
    seen(items);
    return { items: items.map((p) => partItem(connection.connection_kind, p, out)), total };
  },
  accept: (text) => {
    const entry = readEntry(text);
    if (entry === null) return null;
    const reason = whyNot(connection.connection_kind, entry, out);
    return reason ? { id: entry, name: entry, detail: reason, icon: EyeOff, reason } : { id: entry, name: entry, detail: "Not found by the last scan", icon: CircleHelp, fresh: "Not found" };
  },
});
