// HOLDS are the categories of a call that ran nothing (#2819, #2438): it
// waited for a person, or a planned run recorded it. The server's
// audit.RanNothing is the same rule.
const HOLDS = ["input_required", "planned"];

/** Whether an audited call was held for a person rather than made: neither a success nor a failure. */
export function isHeld(event: { error_category?: string }): boolean {
  return HOLDS.includes(event.error_category ?? "");
}
