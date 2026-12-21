import type { CallRecord, FileSent } from "@/api/admin/types";
import { displayRef } from "@/lib/refScheme";
import { callSummary } from "./outcome";

// The request of a call that sent stored files (#3201), as a reader sees it:
// the request line, then each field of the form, or the file that was the
// whole body, as its reference and version.

/** shortRef is a reference with its id cut to what tells it apart at a glance. */
export function shortRef(reference: string): string {
  const shown = displayRef(reference);
  const at = shown.lastIndexOf(":") + 1;
  return shown.length - at > 8 ? `${shown.slice(0, at + 4)}…` : shown;
}

const named = (file: FileSent) => `${shortRef(file.reference)} version ${file.version}`;

/** formOf is a form's fields: the body itself, or a string holding it as JSON. */
function formOf(body: unknown): Record<string, unknown> {
  let value = body;
  if (typeof value === "string") {
    try {
      value = JSON.parse(value);
    } catch {
      return {};
    }
  }
  return value !== null && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
}

function fieldText(value: unknown): string {
  if (typeof value === "string") return value;
  const part = formOf(value);
  if ("content" in part || "content_base64" in part) return String(part.filename ?? part.content_type ?? "typed in the call");
  return JSON.stringify(value);
}

const isFile = (value: unknown) => "content_ref" in formOf(value);

/**
 * requestText is the request of record. args are the call's own arguments,
 * absent once its audit event is no longer kept: the files are still named.
 */
export function requestText(record: CallRecord, args?: Record<string, unknown>): string {
  const files = record.files_sent ?? [];
  const line = callSummary(record);
  if (files.length === 0) return line;
  const parts = files.filter((f) => f.part);
  if (parts.length === 0) return [line, ...files.map((f) => `body_ref: ${named(f)}`)].join("\n");
  const typed = Object.entries(formOf(args?.body)).flatMap(([name, value]) =>
    (Array.isArray(value) ? value : [value]).filter((v) => !isFile(v)).map((v) => `${name}: ${fieldText(v)}`),
  );
  return [line, "multipart/form-data", ...typed, ...parts.map((f) => `${f.part}: ${named(f)}`)].join("\n");
}
