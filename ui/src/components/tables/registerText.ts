import { TableApiError } from "@/api/tables/hooks";
import { CSV_NEEDS_REPAIR } from "@/api/tables/types";

// needsRepair reports whether a refusal is one the platform can offer to
// correct. It matches the problem type rather than the message: the sentence a
// person reads is prose and is free to change.
export function needsRepair(err: unknown): boolean {
  return err instanceof TableApiError && err.type === CSV_NEEDS_REPAIR;
}

// suggestName renders the default table name the server would derive, so the
// placeholder shows what leaving the field empty produces rather than an
// unrelated example.
export function suggestName(filename: string): string {
  const stem = filename.replace(/\.[^.]+$/, "");
  const slug = stem
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "");
  return slug || "table";
}

// errorText renders what the platform refused with. Its refusals name what to
// do next -- the object in the way, who holds the name -- so they are shown as
// written rather than replaced with a generic failure.
export function errorText(err: unknown): string {
  if (err instanceof TableApiError) {
    return err.detail;
  }
  return err instanceof Error ? err.message : "The registration failed.";
}
