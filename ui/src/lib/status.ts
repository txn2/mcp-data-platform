// The words the portal uses for how something stands (#3278). One word for one
// meaning, wherever it is shown. Each tone has its own shape, so a status is
// told apart without its color.

export type Tone = "ok" | "go" | "wait" | "warn" | "bad" | "off";

export interface StatusWord {
  word: string;
  tone: Tone;
  meaning: string;
}

const w = (word: string, tone: Tone, meaning: string): StatusWord => ({ word, tone, meaning });

export const STATUS_WORDS: { group: string; words: StatusWord[] }[] = [
  {
    group: "Runs and jobs",
    words: [
      w("Waiting", "wait", "Not started yet. Another run has to finish first."),
      w("Running", "go", "In progress."),
      w("Done", "ok", "Finished successfully."),
      w("Completed with problems", "warn", "Finished, but some parts failed."),
      w("Failed", "bad", "Ended with an error. The reason is shown next to it."),
      w("Refused", "bad", "Not allowed by a rule. The rule is shown next to it."),
      w("Stopped", "off", "Stopped by a person or by a time limit."),
      w("Not checked", "warn", "The check could not be completed."),
      w("Skipped", "off", "Not needed this time."),
    ],
  },
  {
    group: "Approvals",
    words: [
      w("Waiting for approval", "wait", "An approver has to approve it first."),
      w("Approved", "ok", "An approver approved it."),
      w("Declined", "bad", "An approver declined it."),
      w("Reported", "warn", "A change at the source was reported. Nothing was changed here."),
      w("Applied", "ok", "The change was approved and made."),
      w("Discarded", "off", "The change was rejected. Nothing was changed."),
      w("Rolled back", "off", "The change was made and then undone."),
      w("Withdrawn", "off", "The person who asked canceled the request."),
      w("Expired", "off", "The deadline passed."),
    ],
  },
  {
    group: "Content",
    words: [
      w("Draft", "wait", "Not finished. Visible only to people it is shared with."),
      w("Published", "ok", "Ready to use."),
      w("Released", "ok", "Live for its users."),
      w("Verified", "ok", "Checked by a person."),
      w("In use", "ok", "Current and in use."),
      w("Outdated", "warn", "Replaced by something newer. Not recommended for new work."),
      w("Archived", "off", "Kept for reference. It cannot be edited."),
      w("Missing", "bad", "The linked item was deleted."),
    ],
  },
  {
    group: "Knowledge",
    words: [
      w("Current", "ok", "The change is still in effect."),
      w("Changed later", "off", "The same item was changed again later."),
      w("Deleted", "off", "The page or table was deleted."),
      w("Undone", "off", "The change was undone."),
      w("May be out of date", "warn", "A related table changed. Not used until someone confirms it."),
      w("Replaced", "off", "Replaced by a newer one."),
      w("Forgotten", "off", "No longer used. It can be restored."),
    ],
  },
  {
    group: "Availability",
    words: [
      w("Online", "ok", "Available to its users."),
      w("Offline", "off", "Visitors see a message instead."),
      w("On", "ok", "Turned on."),
      w("Off", "off", "Turned off."),
      w("Paused", "off", "Paused until someone resumes it."),
      w("Working", "ok", "The last check was successful."),
      w("Working, with problems", "warn", "Available, but slow or incomplete."),
      w("No activity", "warn", "Turned on, but nothing was received for a day."),
      w("Failing", "bad", "The last attempts failed."),
      w("Revoked", "off", "Access was revoked. It cannot be used again."),
      w("Up to date", "ok", "The latest version is in use."),
      w("Late", "warn", "Past its deadline."),
    ],
  },
  {
    group: "Work items",
    words: [
      w("Backlog", "wait", "Not planned yet."),
      w("To Do", "wait", "Planned."),
      w("Blocked", "bad", "Waiting for something else."),
      w("Done", "ok", "Finished."),
      w("Dropped", "off", "It is no longer needed."),
    ],
  },
  {
    group: "Comments and feedback",
    words: [
      w("Open", "wait", "Not answered yet."),
      w("Answered", "go", "Someone replied. Not resolved yet."),
      w("Accepted", "go", "Accepted. No change has been made yet."),
      w("Planned", "go", "Planned. There is no date yet."),
      w("Shipped", "ok", "Released. The version is shown next to it."),
      w("Resolved", "ok", "Fixed or otherwise settled."),
      w("Confirmed", "ok", "The author confirmed the fix."),
      w("Reopened", "bad", "The author says it is not fixed."),
      w("Won’t fix", "off", "No change will be made."),
    ],
  },
];

const TONES = new Map(STATUS_WORDS.flatMap((g) => g.words.map((s) => [s.word, s.tone] as const)));

/** The tone of a word in the table. An unknown word has none, so it reads as out of use. */
export const toneOf = (word: string): Tone => TONES.get(word) ?? "off";
