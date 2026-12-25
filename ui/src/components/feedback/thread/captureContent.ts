import type { ThreadEvent } from "@/api/portal/types";
import { showNumber } from "@/lib/quantity";

// The bounds the server holds an insight's text to: MinContentLen and
// MaxContentLen in pkg/memory/types.go. The server still enforces them; these
// only say what the panel offers, and a refusal shows the server's own words.
export const INSIGHT_MIN = 10;
export const INSIGHT_MAX = 4000;

/** insightLength is the size the server measures: characters of the trimmed text, where an accented letter or an emoji is one. */
export const insightLength = (text: string): number => [...text.trim()].length;

export interface InsightTextCheck {
  /** The text can be sent. */
  ok: boolean;
  /** What to change, or "". */
  hint: string;
  count: string;
}

/** checkInsightText says whether a text can be sent, and why not. */
export function checkInsightText(text: string): InsightTextCheck {
  const size = insightLength(text);
  const count = `${showNumber(size)} of ${showNumber(INSIGHT_MAX)}`;
  if (size > INSIGHT_MAX) return { ok: false, count, hint: `${showNumber(size - INSIGHT_MAX)} too many. Shorten it to send it.` };
  if (size < INSIGHT_MIN) return { ok: false, count, hint: `Write at least ${INSIGHT_MIN} characters.` };
  return { ok: true, count, hint: "" };
}

/** lastSaid is what the text to send starts with: the last message, where what was learned usually stands. */
export function lastSaid(title: string | undefined, events: ThreadEvent[] | undefined): string {
  const said = (events ?? []).filter((e) => e.event_type === "comment" && !e.deleted_at && e.body?.trim());
  return said[said.length - 1]?.body?.trim() ?? title?.trim() ?? "";
}
