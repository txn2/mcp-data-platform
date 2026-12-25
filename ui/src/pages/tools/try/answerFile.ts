import type { AnswerPart, ToolAnswer } from "@/api/admin/hooks/tools";
import { isValues } from "./draft";

// The answer of a run as a table, as text to copy and as a file (#3443).

export interface AnswerTable {
  columns: string[];
  rows: unknown[][];
}

/** The rows of a query, for an answer that has them. */
export function tableOf(answer: ToolAnswer | undefined): AnswerTable | null {
  const s = answer?.structured;
  if (!isValues(s) || !Array.isArray(s.columns) || !Array.isArray(s.rows)) return null;
  const columns = s.columns.map((c) => String(isValues(c) ? c.name : c));
  return { columns, rows: s.rows.map((r: unknown) => (Array.isArray(r) ? r : columns.map((c) => (isValues(r) ? r[c] : undefined)))) };
}

export const partsOf = (answer: ToolAnswer | undefined): AnswerPart[] => answer?.content ?? [];

/** The texts of the answer. A tool that answers with values repeats them as text, which is left out. */
export function textsOf(answer: ToolAnswer | undefined): string[] {
  return answer?.structured === undefined || answer.structured === null ? partsOf(answer).filter((p) => p.type === "text" && p.text).map((p) => p.text!) : [];
}

export const hasValues = (answer: ToolAnswer | undefined) => answer?.structured !== undefined && answer.structured !== null;

/** Everything the answer says, as text. */
export const wholeText = (answer: ToolAnswer | undefined): string => (hasValues(answer) ? JSON.stringify(answer!.structured, null, 2) : textsOf(answer).join("\n\n"));

export const cellText = (v: unknown): string => {
  if (v === null || v === undefined) return "";
  return typeof v === "object" ? JSON.stringify(v) : String(v);
};

// A cell that begins like a formula is one to a spreadsheet, so it is marked as text.
const FORMULA = /^[=+\-@\t\r]/;
const csvCell = (v: unknown): string => {
  const text = cellText(v);
  const safe = typeof v === "string" && FORMULA.test(text) ? `'${text}` : text;
  return /[",\n\r]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
};

export const toCsv = ({ columns, rows }: AnswerTable): string => [columns, ...rows].map((r) => r.map(csvCell).join(",")).join("\r\n");

export function toBlob({ data = "", mime = "application/octet-stream" }: AnswerPart): Blob {
  const text = atob(data);
  return new Blob([Uint8Array.from(text, (c) => c.charCodeAt(0))], { type: mime });
}
