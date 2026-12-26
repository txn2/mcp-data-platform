import type { Answered } from "@/api/appdb/console";
import { sayValue } from "./sql";

// The rows of a query as a file and as text to paste.

const NUMBER = /^-?\d+(\.\d+)?$/;

/** A text that a spreadsheet would run as a formula starts with an apostrophe, as in the server's own files (internal/csvcell). */
function cell(value: unknown): string {
  if (value === null || value === undefined) return "";
  const text = sayValue(value);
  const safe = /^[=+\-@\t\r]/.test(text) && !NUMBER.test(text) ? `'${text}` : text;
  return /[",\r\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
}

export const asCsv = ({ columns, rows }: Pick<Answered, "columns" | "rows">): string =>
  [(columns ?? []).map((c) => cell(c.name)), ...(rows ?? []).map((row) => row.map(cell))].map((line) => line.join(",")).join("\r\n");

/** Tabs between the columns, which a spreadsheet and a table in a document both take. */
export const asTabs = ({ columns, rows }: Pick<Answered, "columns" | "rows">): string =>
  [(columns ?? []).map((c) => c.name), ...(rows ?? []).map((row) => row.map((v) => (v === null ? "" : sayValue(v).replace(/[\t\r\n]+/g, " "))))].map((line) => line.join("\t")).join("\n");

export function saveCsv(answer: Answered, name: string): void {
  const url = URL.createObjectURL(new Blob([asCsv(answer)], { type: "text/csv" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  link.click();
  URL.revokeObjectURL(url);
}
