import type { TestAnswer } from "@/api/admin/hooks/connectionList";
import { sayReason } from "./words";

const SHORT = 120;

/** How a test ended, in one sentence. */
export function sayTest(name: string, { ok, refused, error, detail }: TestAnswer): string {
  if (ok) return `“${name}” answered`;
  if (error?.startsWith("Not tested")) return `“${name}” was not tested: a secret it sends has no value yet`;
  if (refused) return `“${name}” answered, but refused the key or password`;
  const why = sayReason(error || detail);
  return `“${name}” did not answer${why ? `: ${why.length > SHORT ? `${why.slice(0, SHORT)}…` : why}` : ""}`;
}
