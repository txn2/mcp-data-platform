import type { ThreadEvent } from "@/api/portal/types";
import { showNumber } from "@/lib/quantity";

// The bounds the server holds an insight's text to: MinContentLen and
// MaxContentLen in pkg/memory/types.go. The server still enforces them; these
// only say what the panel offers, and a refusal shows the server's own words.
export const INSIGHT_MIN_BYTES = 10;
export const INSIGHT_MAX_BYTES = 4000;

/** insightBytes is the size the server measures: UTF-8 bytes of the trimmed text. */
export function insightBytes(text: string): number {
  return new TextEncoder().encode(text.trim()).length;
}

export interface InsightTextCheck {
  /** The text can be sent. */
  ok: boolean;
  /** What to change, or "". */
  hint: string;
  count: string;
}

/**
 * checkInsightText says whether a text can be sent, and why not. The count is
 * the server's, in which a letter with an accent is more than one.
 */
export function checkInsightText(text: string): InsightTextCheck {
  const size = insightBytes(text);
  const count = `${showNumber(size)} of ${showNumber(INSIGHT_MAX_BYTES)}`;
  if (size > INSIGHT_MAX_BYTES) return { ok: false, count, hint: `${showNumber(size - INSIGHT_MAX_BYTES)} too many. Shorten it to send it.` };
  if (size < INSIGHT_MIN_BYTES) return { ok: false, count, hint: `Write at least ${INSIGHT_MIN_BYTES} characters.` };
  return { ok: true, count, hint: "" };
}

/** lastSaid is what the text to send starts with: the last message, where what was learned usually stands. */
export function lastSaid(title: string | undefined, events: ThreadEvent[] | undefined): string {
  const said = (events ?? []).filter((e) => e.event_type === "comment" && !e.deleted_at && e.body?.trim());
  return said[said.length - 1]?.body?.trim() ?? title?.trim() ?? "";
}
