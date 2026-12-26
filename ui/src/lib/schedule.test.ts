import { describe, expect, it } from "vitest";

import { clockChanges, DAY, momentsOf, nextRuns, readCron, runsBetween, type Cron, type CronTimes } from "./scheduleCron";
import { choiceOf, cronOf, monthsWithout, newChoice, readTime, sameTimes, withKind } from "./scheduleChoice";
import { busiest, chosenLanes, countText, lanesOf, placeIn, spanOf, spanText, startCounts, today, troubleText, type RunState } from "./scheduleTimeline";
import { clockNotes, cronSentence, forReader, momentText, type Here } from "./scheduleWords";

const HOME = "America/Chicago";
/** Tuesday, December 22, 2026, 4:10 PM in Chicago. */
const NOW = Date.UTC(2026, 11, 22, 22, 10);
const HERE: Here = { now: NOW, zone: HOME };

function cron(text: string, lastDay = true): Cron {
  const read = readCron(text, { lastDay });
  if ("error" in read) throw new Error(read.error);
  return read;
}
const wrong = (text: string, lastDay = false) => {
  const read = readCron(text, { lastDay });
  return "error" in read ? read.error : "";
};
const next = (text: string, zone = HOME, n = 2, from = NOW) => nextRuns(cron(text), zone, from, n).map((r) => new Date(r.at).toISOString());

describe("reading an expression", () => {
  it.each([
    ["", "Enter an expression, such as 0 8 * * 1-5."],
    ["0 8 * *", "The expression has 4 parts, but needs 5"],
    ["0 25 * * *", "The hour is 25. It goes from 0 to 23."],
    ["0 8 * * 7", "Sunday is 0."],
    ["0 8 * * FOO", "“FOO” is not a valid day of the week. Use 0 to 6"],
    ["0 17-9 * * *", "The hour goes from 17 back to 9."],
    ["*/0 * * * *", "The step of the minute is 0."],
    ["TZ=UTC 0 8 * * *", "Use the time zone field instead."],
    ["@often", "@often is not supported."],
    ["@every 10s", "The minimum interval is one minute."],
    ["0 8 1,,2 * *", "is not a valid day of the month"],
  ])("says what is wrong with %s", (text, message) => expect(wrong(text)).toContain(message));

  it("takes L for the last day only where the server does", () => {
    expect(wrong("0 8 L * *")).toContain("“L” is not a valid day of the month");
    expect(wrong("0 8 L * *", true)).toBe("");
  });

  it("reads names, steps and an open step as the server does", () => {
    expect(cron("5/20 8 * jan-MAR mon,FRI")).toMatchObject({ minute: { values: [5, 25, 45] }, month: { values: [1, 2, 3] }, weekday: { values: [1, 5] } });
  });
});

describe("when it runs", () => {
  it("starts tomorrow when today's time has passed", () => {
    expect(next("0 8 * * 1-5")).toEqual(["2026-12-23T14:00:00.000Z", "2026-12-24T14:00:00.000Z"]);
  });

  it("leaves out a month without the day, and finds a leap day years away", () => {
    expect(next("0 9 31 * *", HOME, 3)).toEqual(["2026-12-31T15:00:00.000Z", "2027-01-31T15:00:00.000Z", "2027-03-31T14:00:00.000Z"]);
    expect(next("0 9 29 2 *", "UTC", 1)).toEqual(["2028-02-29T09:00:00.000Z"]);
    expect(next("0 9 30 2 *")).toEqual([]);
  });

  it("runs on the last day of every month", () => {
    expect(next("0 9 L * *", "UTC", 3)).toEqual(["2026-12-31T09:00:00.000Z", "2027-01-31T09:00:00.000Z", "2027-02-28T09:00:00.000Z"]);
  });

  it("runs when either the date or the day of the week fits", () => {
    expect(next("0 9 25 * MON", "UTC", 3)).toEqual(["2026-12-25T09:00:00.000Z", "2026-12-28T09:00:00.000Z", "2027-01-04T09:00:00.000Z"]);
  });

  it("leaves out a time the clocks go forward over, and runs twice when they go back", () => {
    const spring = Date.UTC(2027, 2, 13, 12);
    expect(next("30 2 * * *", HOME, 1, spring)).toEqual(["2027-03-15T07:30:00.000Z"]);
    const autumn = Date.UTC(2027, 10, 6, 12);
    expect(nextRuns(cron("30 1 * * *"), HOME, autumn, 2)).toEqual([
      { at: Date.UTC(2027, 10, 7, 6, 30), turn: 1 },
      { at: Date.UTC(2027, 10, 7, 7, 30), turn: 2 },
    ]);
    expect(momentsOf(Date.UTC(2027, 2, 14, 2, 30), HOME)).toEqual([]);
  });

  it("counts every run between two moments", () => {
    expect(runsBetween(cron("*/15 * * * *") as CronTimes, HOME, NOW, NOW + DAY)).toHaveLength(96);
  });

  it("counts a length of time from now", () => {
    expect(next("@every 1h30m", HOME, 2)).toEqual(["2026-12-22T23:40:00.000Z", "2026-12-23T01:10:00.000Z"]);
  });
});

describe("the nights when clocks change", () => {
  it("finds both, with the time the clock showed", () => {
    const from = Date.UTC(2027, 0, 1) / DAY;
    expect(clockChanges(HOME, from, 365)).toEqual([
      { day: Date.UTC(2027, 2, 14) / DAY, forward: true, wall: Date.UTC(2027, 2, 14, 2) },
      { day: Date.UTC(2027, 10, 7) / DAY, forward: false, wall: Date.UTC(2027, 10, 7, 2) },
    ]);
    expect(clockChanges("Asia/Tokyo", from, 365)).toEqual([]);
  });
});

describe("the sentence", () => {
  it.each([
    ["0 8 * * 1-5", "Weekdays at 8:00 AM, Chicago time"],
    ["0 9,17 * * *", "Every day at 9:00 AM and 5:00 PM, Chicago time"],
    ["*/15 * * * *", "Every 15 minutes, Chicago time"],
    ["*/30 9-17 * * 1-5", "Every 30 minutes from 9:00 AM to 5:30 PM, on weekdays, Chicago time"],
    ["*/10 8,12 * * *", "Every 10 minutes in the hours of 8:00 AM and 12:00 PM, Chicago time"],
    ["* * * * *", "Every minute, Chicago time"],
    ["0 * * * *", "Every hour on the hour, Chicago time"],
    ["5,35 * * * 1", "Every hour at :05 and :35, on Mondays, Chicago time"],
    ["0 */6 * * *", "Every 6 hours from 12:00 AM, Chicago time"],
    ["0 8 * * 1-4", "Mondays to Thursdays at 8:00 AM, Chicago time"],
    ["0 8 * * 0,6", "Saturdays and Sundays at 8:00 AM, Chicago time"],
    ["0 9 31 * *", "On the 31st of each month at 9:00 AM, Chicago time"],
    ["0 9 L 1,7 *", "On the last day of January and July at 9:00 AM, Chicago time"],
    ["0 9 11,22 3 *", "On March 11 and 22 at 9:00 AM, Chicago time"],
    ["0 9 1-7 * MON", "On the 1st, 2nd, 3rd, 4th, 5th, 6th and 7th of each month, and also on every Monday at 9:00 AM, Chicago time"],
    ["0 8 * 6 1-5", "Weekdays in June at 8:00 AM, Chicago time"],
    ["0 0-6 * * *", "7 times a day, first at 12:00 AM, last at 6:00 AM"],
    ["@every 90m", "Every 90 minutes, starting when it was saved"],
    ["@every 2h", "Every 2 hours, starting when it was saved"],
  ])("%s", (text, sentence) => expect(cronSentence(cron(text), HOME)).toContain(sentence));

  it("names the day, and the reader's own time when it differs", () => {
    const at = Date.UTC(2026, 11, 23, 16);
    expect(momentText(at, "America/Los_Angeles", HERE)).toBe("tomorrow, Wednesday, Dec 23, 8:00 AM");
    expect(forReader(at, "America/Los_Angeles", HERE)).toBe("10:00 AM for you");
    expect(forReader(Date.UTC(2026, 11, 23, 23), "Asia/Tokyo", HERE)).toBe("Wednesday, 5:00 PM for you");
    expect(forReader(at, HOME, HERE)).toBe("");
    expect(momentText(Date.UTC(2027, 0, 5, 14), HOME, HERE)).toBe("Tuesday, Jan 5, 2027, 8:00 AM");
  });

  it("says before it happens what the clocks do", () => {
    expect(clockNotes(cron("30 2 * * *"), HOME, HERE)).toEqual(["On Sunday, Mar 14, 2027, the clocks go forward and skip 2:30 AM. The automation does not run at that time."]);
    expect(clockNotes(cron("30 1 * * *"), HOME, HERE)).toEqual(["On Sunday, Nov 7, 2027, the clocks go back and 1:30 AM occurs twice. The automation runs both times."]);
    expect(clockNotes(cron("0 8 * * *"), HOME, HERE)).toEqual([]);
    expect(clockNotes(cron("*/5 * * * *"), HOME, HERE)).toEqual([]);
  });
});

describe("the choice", () => {
  it.each([["8", [8, 0]], ["8:30", [8, 30]], ["8am", [8, 0]], ["12 a.m.", [0, 0]], ["20:00", [20, 0]], ["1230pm", [12, 30]], ["25:00", null], ["13pm", null], ["8:75", null], ["noon", null]])(
    "reads the time %s", (text, time) => expect(readTime(text)).toEqual(time),
  );

  it.each(["*/15 * * * *", "0 */6 * * *", "5 * * * *", "0 8 * * 1-5", "30 9,17 * * 0,6", "0 8 * * *", "0 9 31 * *", "0 9 L 1,4,7,10 *", "15 6 1 1,7 *"])(
    "shows %s as a choice and gives the same expression back", (text) => {
      const choice = choiceOf(text, { lastDay: true });
      expect(choice.kind).not.toBe("cron");
      expect(cronOf(choice, { lastDay: true })).toEqual({ cron: text });
    },
  );

  it.each(["*/7 * * * *", "0 8 1,15 * *", "0 8 1 3 *", "0 8 * 6 *", "0 9 1-7 * MON", "@daily", "@every 30m", "0 25 * * *"])(
    "leaves %s as an expression", (text) => expect(choiceOf(text)).toMatchObject({ kind: "cron", cron: text }),
  );

  it("says what is missing and where", () => {
    expect(cronOf({ ...newChoice(), days: [] })).toMatchObject({ part: "days" });
    expect(cronOf({ ...newChoice(), times: ["8:00 AM", "12:30 PM"] })).toMatchObject({ part: "times", index: 1, error: expect.stringContaining("here :00. Add another schedule for 12:30 PM.") });
    expect(cronOf({ ...newChoice(), times: ["later"] })).toMatchObject({ part: "times", index: 0, error: expect.stringContaining("“later” is not a valid time.") });
    expect(cronOf({ ...newChoice(), kind: "hours", minute: "75" })).toMatchObject({ part: "minute" });
    expect(cronOf({ ...newChoice(), kind: "cron", cron: "0 9 30 2 *" })).toMatchObject({ part: "cron", error: "The schedule would never run, because this date does not exist." });
  });

  it("keeps a typed expression while the person looks at the other ways", () => {
    const typed = { ...newChoice(), kind: "cron" as const, cron: "0 8 * * MON-FRI" };
    const days = withKind(typed, "days");
    expect(days).toMatchObject({ kind: "days", times: ["8:00 AM"], days: [1, 2, 3, 4, 5] });
    expect(withKind(withKind(days, "months"), "cron").cron).toBe("0 8 * * MON-FRI");
    expect(withKind({ ...days, days: [1] }, "cron").cron).toBe("0 8 * * 1");
  });

  it("names the months without the day", () => {
    expect(monthsWithout(31, "1")).toEqual(["February", "April", "June", "September", "November"]);
    expect(monthsWithout(29, "1")).toEqual(["February"]);
    expect(monthsWithout("last", "1")).toEqual([]);
    expect(monthsWithout(31, "3")).toEqual(["April"]);
  });

  it("knows the same times written another way", () => {
    expect(sameTimes("0 8 * * 1-5", "0 8 * * MON,TUE,WED,THU,FRI")).toBe(true);
    expect(sameTimes("@daily", "0 0 * * 0-6")).toBe(true);
    expect(sameTimes("0 8 * * 1-5", "0 8 * * *")).toBe(false);
    expect(sameTimes("@every 1h", "@every 60m")).toBe(true);
    expect(sameTimes("0 8 29 2 *", "0 8 28 2 *")).toBe(false);
    expect(sameTimes("bad", "worse")).toBe(false);
  });
});

describe("many schedules on one day or week", () => {
  const span = spanOf({ by: "week", day: today(HERE) }, HOME);
  const daily = (id: string, text: string, state: RunState = "planned") => ({
    id, name: id, status: undefined as { kind: string } | undefined,
    runs: runsBetween(cron(text) as CronTimes, HOME, span.from, span.to).map((r) => ({ at: r.at, state })),
  });

  it("starts a week on Monday and names it", () => {
    expect(spanText(span, HERE)).toBe("Monday, Dec 21 to Sunday, Dec 27");
    expect(spanText(spanOf({ by: "day", day: today(HERE) }, HOME), HERE)).toBe("Today, Tuesday, Dec 22");
  });

  it("finds the minute that three or more share, counting what runs all day only there", () => {
    const three = lanesOf([daily("a", "0 8 * * *"), daily("b", "0 8 * * *"), daily("c", "*/15 * * * *")], span);
    expect(three.map((l) => l.allDay)).toEqual([false, false, true]);
    expect(busiest(three)).toEqual({ at: Date.UTC(2026, 11, 21, 14), count: 3 });
    expect(busiest(three.slice(0, 2))).toBeNull();
    expect(busiest(three.slice(2))).toBeNull();
  });

  it("does not count a paused run as a start", () => {
    const lanes = lanesOf([daily("a", "0 8 * * *", "off"), daily("b", "0 8 * * *"), daily("c", "0 8 * * *")], span);
    expect(busiest(lanes)).toBeNull();
    expect(startCounts(lanes, span, placeIn(span, HOME)).reduce((a, b) => a + b)).toBe(14);
  });

  it("puts a run where the clock shows it, also in a week the clocks change", () => {
    const spring = spanOf({ by: "week", day: Date.UTC(2027, 2, 14) / DAY }, HOME);
    const noon = momentsOf(Date.UTC(2027, 2, 14, 12), HOME)[0]!;
    expect(placeIn(spring, HOME)(noon)).toBeCloseTo(6.5 / 7, 6);
  });

  it("says in words what the drawing shows", () => {
    const runs = daily("a", "0 8 * * *", "failed").runs;
    expect(countText([...runs, { at: 0, state: "planned" }])).toBe("7 failed and 1 planned");
    expect(troubleText(runs, span, HERE)).toBe("Failed at Mon 8:00 AM, Tue 8:00 AM, Wed 8:00 AM, Thu 8:00 AM, Fri 8:00 AM and 2 more times.");
  });

  it("filters by words, by state and by the shared minute", () => {
    const lanes = lanesOf([{ ...daily("Load receipts", "0 8 * * *"), status: { kind: "late" } }, daily("Load prices", "0 9 * * *", "failed")], span);
    const names = (choice: Partial<Parameters<typeof chosenLanes>[1]>) => chosenLanes(lanes, { find: "", only: "", at: null, ...choice }).map((l) => l.schedule.id);
    expect(names({ find: "load rec" })).toEqual(["Load receipts"]);
    expect(names({ only: "failed" })).toEqual(["Load prices"]);
    expect(names({ only: "running" })).toEqual(["Load receipts"]);
    expect(names({ only: "off" })).toEqual([]);
    expect(names({ at: Date.UTC(2026, 11, 21, 14) })).toEqual(["Load receipts"]);
  });
});
