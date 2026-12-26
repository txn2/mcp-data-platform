import type { Question, Submission } from "@/api/automations/submissions";
import { sayDate } from "@/lib/values";

// What somebody typed into a form, as text. It is never read as anything else.

export interface SentFile {
  name: string;
  size?: number;
  resource_id?: string;
  deleted?: boolean;
}

export const questionOf = (q: Question) => q.label || q.name;

const isFile = (v: unknown): v is SentFile => typeof v === "object" && v !== null && "name" in v;

export const filesOf = (value: unknown): SentFile[] => (Array.isArray(value) ? value.filter(isFile) : isFile(value) ? [value] : []);

const DAY = /^\d{4}-\d{2}-\d{2}$/;

function sayOne(value: unknown, type: string): string {
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (value === null || value === undefined) return "";
  if (isFile(value)) return String(value.name);
  if (type === "date" && DAY.test(String(value))) return sayDate(new Date(`${String(value)}T12:00:00`));
  return typeof value === "object" ? JSON.stringify(value) : String(value);
}

/** An answer in words, and "" where nothing was answered. */
export const sayAnswer = (value: unknown, type = "text"): string => (Array.isArray(value) ? value.map((v) => sayOne(v, type)).join(", ") : sayOne(value, type));

/** What stands in the list for one answer, and whether it is one. */
export function inList(s: Submission, q: Question): { text: string; none: boolean } {
  if (!s.asked.includes(q.name)) return { text: "Not asked", none: true };
  if (s.encrypted?.includes(q.name)) return { text: "Encrypted", none: true };
  const text = sayAnswer(s.answers[q.name], q.type);
  return text ? { text, none: false } : { text: q.type === "file" ? "None" : "Empty", none: true };
}
