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
    group: "Work that runs",
    words: [
      w("Waiting", "wait", "It has not started. Something else is running first."),
      w("Running", "go", "It is working now."),
      w("Done", "ok", "It finished, and it worked."),
      w("Done, with problems", "warn", "It finished, but part of it did not work."),
      w("Failed", "bad", "It did not work. The reason is beside it."),
      w("Refused", "bad", "The rules do not allow it. Which rule is beside it."),
      w("Stopped", "off", "A person stopped it, or it ran out of time. Which one is beside it."),
      w("Not checked", "warn", "It could not be checked. The reason is beside it."),
      w("Skipped", "off", "It was not needed this time."),
    ],
  },
  {
    group: "Things that need a yes",
    words: [
      w("Waiting for approval", "wait", "Someone has to say yes first."),
      w("Approved", "ok", "Someone said yes."),
      w("Declined", "bad", "Someone said no. Their reason is beside it."),
      w("Reported", "warn", "Something changed at the source. Nothing was changed here."),
      w("Applied", "ok", "Someone said yes, and the change is made."),
      w("Discarded", "off", "It was not wanted, and nothing was changed."),
      w("Rolled back", "off", "The change was made, and then taken back."),
      w("Withdrawn", "off", "The person who asked took it back."),
      w("Expired", "off", "The time for it ran out."),
    ],
  },
  {
    group: "Things people make",
    words: [
      w("Draft", "wait", "Not finished. Only people it is shared with see it."),
      w("Published", "ok", "Finished and ready to use."),
      w("Released", "ok", "It is where people use it."),
      w("Verified", "ok", "Someone checked it. Who and when is beside it."),
      w("In use", "ok", "It is current. For projects, epics, memories and knowledge pages."),
      w("Outdated", "warn", "Still here, but something newer should be used."),
      w("Archived", "off", "Kept, but out of the way. Nobody can change it."),
      w("Missing", "bad", "The linked item was deleted."),
    ],
  },
  {
    group: "What is known",
    words: [
      w("In place", "ok", "It is as this change left it."),
      w("Changed later", "off", "Someone changed the same thing later."),
      w("Deleted since", "off", "The page or table is gone."),
      w("Undone", "off", "It was put back to what it was before."),
      w("May be out of date", "warn", "Something it is about changed. It is not used until someone says it is right."),
      w("Replaced", "off", "A newer one took its place."),
      w("Forgotten", "off", "It is not used any more, and can be brought back."),
    ],
  },
  {
    group: "Things that are on",
    words: [
      w("Online", "ok", "People can open it."),
      w("Offline", "off", "People see a message instead."),
      w("On", "ok", "It runs when its time comes, or when it is needed."),
      w("Off", "off", "It does not run until someone turns it on."),
      w("Paused", "off", "A person stopped it for a while. It goes on when someone resumes it."),
      w("Working", "ok", "The last try worked."),
      w("Working, with problems", "warn", "It works, but slower or not completely."),
      w("Quiet", "warn", "It is on, but nothing has come in for a day."),
      w("Failing", "bad", "The last tries did not work."),
      w("Revoked", "off", "Its access was taken away. It cannot be used again."),
      w("Up to date", "ok", "It has the newest."),
      w("Late", "warn", "It should have been brought up to date by now."),
    ],
  },
  {
    group: "Work items",
    words: [
      w("Backlog", "wait", "Kept for later. Nobody has planned it."),
      w("To Do", "wait", "Planned, and not finished yet."),
      w("Blocked", "bad", "It waits for something. What is beside it."),
      w("Done", "ok", "The work is finished."),
      w("Dropped", "off", "It is no longer needed."),
    ],
  },
  {
    group: "Comments and feedback",
    words: [
      w("Open", "wait", "Nobody has answered."),
      w("Answered", "go", "Someone answered. It is not settled yet."),
      w("Accepted", "go", "Someone read it and agrees. Nothing is changed yet."),
      w("Planned", "go", "It will be made. When is not promised."),
      w("Shipped", "ok", "It is made. In which version is beside it."),
      w("Resolved", "ok", "It was settled, or put right."),
      w("Confirmed", "ok", "The person who wrote it says it is right now."),
      w("Not right yet", "bad", "The person who wrote it says it is not. It is open again."),
      w("Won’t fix", "off", "It stays as it is. The reason is beside it."),
    ],
  },
];

const TONES = new Map(STATUS_WORDS.flatMap((g) => g.words.map((s) => [s.word, s.tone] as const)));

/** The tone of a word in the table. An unknown word has none, so it reads as out of use. */
export const toneOf = (word: string): Tone => TONES.get(word) ?? "off";
