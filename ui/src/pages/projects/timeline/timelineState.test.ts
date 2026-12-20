import { describe, expect, it } from "vitest";
import type { TimelineEntry, TimelineMarks } from "@/api/portal/hooks/projectTimeline";
import { dayOpened, marksOf, rowsOf, step } from "./chartModel";
import { cluster, DAY, queryOf, rangeOf, readState, stateQuery, unfiltered, wholeRange, zoomed, type TimelineState, momentsOf } from "./timelineState";
import { byDay, createdLine, dayLabel, markdownOf, spanLabel, ticksOf, whoLabel } from "./timelineWords";

// #3159: the address, the drawing's arithmetic and the words of a timeline.

const at = (day: number, hour = 12) => new Date(2026, 11, day, hour).toISOString();
const NOW = new Date(2026, 11, 19, 15).getTime();

const entry = (over: Partial<TimelineEntry>): TimelineEntry => ({ id: "1", at: at(18), kind: "site", action: "published", agent: false, summary: "www published", project: "p", project_name: "Acme", ...over });

describe("the address", () => {
  const full: TimelineState = { view: "log", preset: "all", range: [Date.parse(at(1)), Date.parse(at(9))], kinds: ["site", "asset"], actions: ["saved"], person: "dana@example.com", sub: true };

  it("gives back the view, the range and every filter", () => {
    expect(readState(`/projects/p/timeline${stateQuery(full)}`)).toEqual(full);
    const month: TimelineState = { ...unfiltered(full), view: "timeline", preset: "month", sub: false };
    expect(readState(`/projects/p/timeline${stateQuery(month)}`)).toEqual(month);
  });

  it("is bare for a timeline as it first opens, and ignores what it does not know", () => {
    const fresh = readState("/projects/p/timeline");
    expect(stateQuery(fresh)).toBe("");
    expect(readState("/projects/p/timeline?view=x&range=decade&kinds=site,nope&from=2026-12-09&to=2026-12-01")).toEqual({ ...fresh, kinds: ["site"] });
  });

  it("asks for a week that ends with today, and for actions in the log only", () => {
    const week: TimelineState = { ...unfiltered(full), view: "timeline", preset: "week", actions: ["saved"] };
    expect(rangeOf(week, NOW)).toEqual([new Date(2026, 11, 13).getTime(), new Date(2026, 11, 20).getTime()]);
    expect(queryOf(week, NOW)).toMatchObject({ from: new Date(2026, 11, 13).toISOString(), actions: [], sub: true });
    expect(queryOf({ ...week, view: "log" }, NOW).actions).toEqual(["saved"]);
    expect(queryOf(unfiltered(full), NOW)).not.toHaveProperty("from");
  });
});

describe("the range", () => {
  it("zooms about a place, which stays where it is", () => {
    expect(zoomed([0, 10 * DAY], 0.5, 0)).toEqual([0, 5 * DAY]);
    expect(zoomed([0, 10 * DAY], 0.5)).toEqual([2.5 * DAY, 7.5 * DAY]);
    expect(zoomed([0, DAY], 0.0001, 0)[1]).toBe(DAY / 24);
  });

  it("is never less than a week for a new project", () => {
    const [from, to] = wholeRange(NOW - 1000, NOW);
    expect(to - from).toBe(7 * DAY);
    expect(wholeRange(NOW - 100 * DAY, NOW)[0]).toBeLessThan(NOW - 100 * DAY);
  });
});

const MARKS: TimelineMarks = {
  from: at(10),
  to: at(20),
  created_at: at(10),
  lanes: [
    {
      kind: "site",
      marks: [
        { from: at(16, 11), to: at(16, 11), count: 1, rolled_back: 0 },
        { from: at(16, 12), to: at(16, 13), count: 2, rolled_back: 0 },
      ],
    },
    { kind: "application", marks: [{ from: at(13), to: at(13), count: 1, rolled_back: 1 }] },
  ],
  days: [{ from: at(17, 0), to: at(18, 0), runs: 200, failed: 1 }],
  failures: [at(17, 3)],
  runs_kept_days: 365,
};

describe("the drawing", () => {
  const x = (t: number) => ((t - Date.parse(at(10, 0))) / DAY) * 100;
  const rows = rowsOf(MARKS);
  const marks = marksOf(MARKS, rows, x, [0, 1000]);

  it("has a row for each kind with a change or a run", () => {
    expect(rows).toEqual(["site", "application", "automation"]);
  });

  it("joins the changes that would overlap, and tells a rollback and a failed run apart", () => {
    expect(marks.map((m) => [m.row, m.shape, m.count])).toEqual([
      [0, "several", 3],
      [1, "rollback", 1],
      [2, "failed", 1],
    ]);
    expect(marks[0]!.label).toBe("Sites, Dec 16: 3 changes");
    const { from, to, kinds } = marks[0]!.opens.query;
    expect([from, kinds]).toEqual([at(16, 11), ["site"]]);
    expect(Date.parse(to!)).toBeGreaterThan(Date.parse(at(16, 13)));
    expect(marks[1]!.opens.title).toBe("Rollback");
  });

  it("keeps apart what has room", () => {
    expect(cluster(MARKS.lanes[0]!.marks, (t) => x(t) * 20, 27).map((c) => c.count)).toEqual([1, 2]);
  });

  it("opens a day's runs from a failed one", () => {
    expect(marks[2]!.opens).toMatchObject({ count: 200, query: { from: at(17, 0), to: at(18, 0), kinds: ["automation"], actions: ["ran"] } });
    expect(dayOpened(MARKS, Date.parse(at(15)))).toBeUndefined();
  });

  it("moves between marks along a row and between rows", () => {
    expect(step(marks, marks[0]!, "ArrowDown")).toBe(marks[1]);
    expect(step(marks, marks[2]!, "ArrowUp")).toBe(marks[1]);
    expect(step(marks, marks[0]!, "ArrowUp")).toBeUndefined();
    expect(step(marks, marks[0]!, "ArrowRight")).toBeUndefined();
  });
});

describe("the words", () => {
  it("name today, and the year only where it is not this one", () => {
    const now = new Date(NOW);
    expect(dayLabel(at(19), now)).toBe("Today, Dec 19");
    expect(dayLabel(at(18), now)).toBe("Dec 18");
    expect(dayLabel(new Date(2025, 2, 4).toISOString(), now)).toBe("Mar 4, 2025");
    expect(spanLabel(at(12), at(14), now)).toBe("Dec 12 to Dec 14");
    expect(createdLine(at(19), "dana@example.com", now)).toMatch(/^Created today by .*dana.*\. Changes to the project/i);
  });

  it("say an agent acted for a person, and what started a run", () => {
    expect(whoLabel(entry({ actor: "dana@example.com", agent: true }))).toMatch(/^agent for .*dana/i);
    expect(whoLabel(entry({ who: "Schedule" }))).toBe("Schedule");
  });

  it("put a run row under the day it counts", () => {
    const run = entry({ id: "2", at: at(18, 0), kind: "automation", runs: { automation: "s", day: "2026-12-17", from: at(17, 0), to: at(18, 0), runs: 1, failed: 0, succeeded: 1 } });
    expect(byDay([entry({}), run]).map((d) => d.entries.length)).toEqual([1, 1]);
  });

  it("copy as Markdown with a note that cannot become markup", () => {
    const md = markdownOf([entry({ actor: "dana@example.com", path: "/portal/sites/www/releases/3", note: "<b>[x](javascript:1)</b>\n# big" })], "https://portal.example.com");
    expect(md).toContain("## December 18, 2026");
    expect(md).toContain("- [www published](https://portal.example.com/portal/sites/www/releases/3) (Site, ");
    expect(md).toContain("\\<b\\>\\[x\\](javascript:1)\\</b\\> \\# big");
  });

  it("name an axis's moments by how long the range is", () => {
    const noon = [new Date(2026, 11, 13, 12)];
    const over = (days: number) => ticksOf([0, days * DAY], noon)[0]!.text;
    expect([over(1), over(7), over(90), over(900)]).toEqual(["12:00 PM", "13 Sun", "Dec 13", "Dec 2026"]);
  });
});

describe("momentsOf", () => {
  const range: [number, number] = [100, 1000];
  const span = (m: { text: number; end: boolean }) => (m.end ? [m.text - 45, m.text] : [m.text, m.text + 45]);

  it.each([
    ["on one day at the right edge", 1000, 1000],
    ["on one day at the left edge", 110, 110],
    ["days apart near the middle", 530, 570],
    ["far apart", 200, 900],
  ])("keeps the two words clear of each other %s", (_name, created, today) => {
    const [a, b] = momentsOf(created, today, range).map(span);
    expect(a![1]! <= b![0]! || b![1]! <= a![0]!).toBe(true);
  });

  it("draws only what is in the range", () => {
    expect(momentsOf(50, 900, range).map((m) => m.word)).toEqual(["Today"]);
    expect(momentsOf(50, 1200, range)).toEqual([]);
  });
});
