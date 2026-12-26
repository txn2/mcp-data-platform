import type { ToolEffect } from "@/api/admin/hooks/enrichmentRules";
import type { ToolPage } from "@/api/admin/hooks/tools";

// What Try it says (#3443).

const CAPITALS = new Set(["sql", "id", "url", "uri", "json", "csv", "html", "api"]);

/** "timeout_seconds" is read as "Timeout seconds". */
export function labelOf(name: string): string {
  const words = name.replace(/([a-z0-9])([A-Z])/g, "$1 $2").split(/[_\s-]+/).filter(Boolean);
  const said = words.map((w) => (CAPITALS.has(w.toLowerCase()) ? w.toUpperCase() : w.toLowerCase())).join(" ");
  return said ? said.charAt(0).toUpperCase() + said.slice(1) : name;
}

export const EFFECT_NOTES: Record<ToolEffect, { title: string; text: string } | null> = {
  reads: null,
  adds: { title: "This runs for real and adds data.", text: "The portal cannot undo it." },
  changes: { title: "This runs for real and can change or delete data.", text: "The portal cannot undo it." },
  unstated: { title: "This runs for real.", text: "The tool does not say whether it changes data." },
};

/** Why these values cannot be sent with the rights of a persona, or nothing. */
export function personaRefused({ run_as: { never, argument, refused, why } }: Pick<ToolPage, "run_as">, values: Record<string, unknown>): string | undefined {
  const asked = argument === undefined ? undefined : values[argument];
  return never || (typeof asked === "string" && refused.includes(asked)) ? (why ?? "This cannot be run with the rights of a persona.") : undefined;
}

const said = (v: unknown): string => {
  if (typeof v === "boolean") return v ? "yes" : "no";
  return typeof v === "object" ? JSON.stringify(v) : String(v);
};

/** The values of a run in one line. */
export function sayValues(values: Record<string, unknown>): string {
  const all = Object.entries(values);
  if (all.length === 0) return "No values";
  return all.map(([k, v]) => (k === "sql" ? String(v).replace(/\s+/g, " ") : `${labelOf(k)}: ${said(v)}`)).join(", ");
}

export const sayValue = (v: unknown): string => (typeof v === "boolean" ? (v ? "Yes" : "No") : said(v));
