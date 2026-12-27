import type { Schedule, ScheduleState } from "@/api/automations/types";
import { nextRuns, readCron } from "@/lib/scheduleCron";

// 135 schedules, 38 of them every few minutes, as an installation that has many
// has them (#3646). They are shown in place of the usual ones while
// "mock-schedules" in the browser's storage is "many".

type Made = [name: string, cron: string, category: string, more?: { off?: boolean; failed?: string[] }];

const OFTEN: Made[] = [
  ["Copy new orders", "* * * * *", "Orders"],
  ["Watch the till queue", "*/5 * * * *", "Stores", { failed: ["9:15", "9:20"] }],
  ["Update the stock levels", "*/10 * * * *", "Stock", { failed: ["0:20"] }],
  ["Check the web shop", "*/15 * * * *", "Web"],
  ["Send waiting messages", "*/15 * * * *", "Messages"],
  ["Load the delivery notes", "*/30 * * * *", "Stock"],
  ["Test the price feed", "*/30 * * * *", "Prices", { off: true }],
  ["Refresh the store dashboard", "0 * * * *", "Stores"],
  ["Match payments with orders", "0 * * * *", "Finance", { failed: ["0:00"] }],
  ["Read the weather for the stores", "0 */3 * * *", "Stores"],
];
const SET: Made[] = [
  ...["Close the day for each store", "Back up the price list", "Count the stock overnight", "Daily sales of Harbor Street", "Daily sales of Northern stores", "Clean up old exports", "Check the rights of new people", "Forecast for the next day", "Send the staff plan"].map((name): Made => [name, "0 22 * * *", "Stores"]),
  ["Load the supplier prices", "10 0 * * *", "Prices", { failed: ["0:10"] }],
  ["Morning report for the store managers", "0 6 * * *", "Reports"],
  ["Remind about open invoices", "0 8 * * 1-5", "Finance"],
  ["Old campaign numbers", "0 11 * * *", "Web", { off: true }],
  ["Weekly report for the board", "0 7 * * 1", "Reports"],
  ["Close the month", "0 7 2 * *", "Finance"],
];
const MINUTES = 38;
const ALL = 135;

const evenly = (count: number, make: (i: number) => Made) => Array.from({ length: count }, (_, i) => make(i));
const few = OFTEN.filter(([, cron]) => cron.startsWith("*")).length;
const made: Made[] = [
  ...OFTEN,
  ...evenly(MINUTES - few, (i) => [`Look for new files of supplier ${i + 1}`, i % 2 ? "*/10 * * * *" : "*/30 * * * *", "Stock"]),
  ...SET,
  ...evenly(ALL - MINUTES - (OFTEN.length - few) - SET.length, (i) => [`Daily numbers of store ${i + 1}`, `${(i * 7) % 60} ${i % 21} * * *`, "Reports"]),
];

function oneOf([name, cron, category, more = {}]: Made, i: number): Schedule & { failed: string[] } {
  const read = readCron(cron, { lastDay: true });
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const state: ScheduleState = more.off ? "paused" : "on";
  return {
    id: `many-${i}`,
    cron_spec: cron,
    timezone: zone,
    enabled: !more.off,
    automation: { id: `many-automation-${i}`, name: `many-${i}`, display_name: name, owner: i % 4 ? "marcus.johnson@example.com" : "sarah.chen@example.com", category, tags: [], projects: [] },
    how_often: "",
    state,
    has_run: true,
    can_change: true,
    next_run_at: more.off || "error" in read ? undefined : new Date(nextRuns(read, zone, Date.now(), 1)[0]!.at).toISOString(),
    failed: more.failed ?? [],
  } as Schedule & { failed: string[] };
}

export const wantsMany = () => typeof localStorage !== "undefined" && localStorage.getItem("mock-schedules") === "many";
export const manySchedules = () => made.map(oneOf);

/** Whether a run of today is one that failed: "9:15" on the clock of the browser. */
export const failedToday = (s: Schedule, at: number): boolean => {
  const day = new Date(at);
  return day.toDateString() === new Date().toDateString() && ((s as { failed?: string[] }).failed ?? []).includes(`${day.getHours()}:${String(day.getMinutes()).padStart(2, "0")}`);
};
