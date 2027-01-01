import { expect, type Page } from "@playwright/test";

import { openFeedback } from "../screenshots/route-actions";
import { chats } from "./states-chat";
import { connections } from "./states-connections";
import { desktop } from "./states-desktop";
import { discussions } from "./states-discussions";
import { planning } from "./states-planning";

/** One state of a page that was approved as a mockup, and what is done to get there. */
export interface ApprovedState {
  ticket: number;
  name: string;
  path: string;
  /** What is on the page once it has loaded. A page that is still loading holds still, and would pass for the real one. */
  shows: string;
  /** What the made-up portal keeps in the browser before the page is opened. */
  kept?: Record<string, string>;
  /** What is pressed or typed on it. */
  then?: (page: Page) => Promise<void>;
  /** The part that is shown. The whole window where it is left out. */
  part?: (page: Page) => ReturnType<Page["locator"]>;
  /** The height of the window where a page is longer than a screen. */
  height?: number;
  /** The same on a phone, where the parts of a page stand under each other. */
  tall?: number;
}

const ITEM = "/portal/projects/prj_web/work";
const box = (page: Page) => page.getByTestId("message-field").first();
const field = (page: Page) => box(page).getByRole("textbox");

const TEXT = "The Pier has nobody at the desk on **Sundays**.\n\n- Leave it out for now\n- Put it back in January\n";
const PICTURE = { name: "Booking page.png", mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgo=", "base64") };

async function openThread(page: Page) {
  await openFeedback(page);
  await page.locator('[data-testid="feedback-panel-body"] [data-thread]').first().click();
  await expect(page.getByTestId("reply-composer")).toBeVisible();
}

const comments: ApprovedState[] = [
  { ticket: 3724, name: "comment-box-empty", path: `${ITEM}/WEB-23`, shows: "I went through it at", part: box },
  { ticket: 3724, name: "comment-box-writing", path: `${ITEM}/WEB-23`, shows: "I went through it at", part: box, then: (page) => field(page).fill(TEXT) },
  { ticket: 3724, name: "work-item-with-comments", path: `${ITEM}/WEB-23`, shows: "I went through it at", height: 2600, tall: 3300 },
  {
    ticket: 3731, name: "comment-box-picture-uploading", path: `${ITEM}/WEB-23`, shows: "I went through it at", part: box, kept: { "mock-upload": "never" },
    then: async (page) => {
      await field(page).fill("The Pier is still offered:\n\n");
      await box(page).locator("input[type=file]").first().setInputFiles(PICTURE);
    },
  },
  { ticket: 3724, name: "reply-in-the-panel", path: "/portal/assets/ast-001", shows: "Q4 Revenue Dashboard", then: openThread },
  { ticket: 3724, name: "reply-in-the-panel-opened", path: "/portal/assets/ast-001", shows: "Q4 Revenue Dashboard", then: async (page) => { await openThread(page); await page.getByTestId("reply-composer").getByRole("textbox").click(); } },
  { ticket: 3731, name: "comment-box-too-long", path: `${ITEM}/WEB-23`, shows: "I went through it at", part: box, then: (page) => field(page).fill("The Pier has nobody at the desk. ".repeat(620)) },
  { ticket: 3731, name: "comment-read", path: `${ITEM}/WEB-23`, shows: "I went through it at", height: 2600, tall: 3300, part: (page) => page.locator("#comment-thr-work-3-e1") },
];

const logbooks: ApprovedState[] = [
  { ticket: 3725, name: "settings-logbooks", path: "/portal/admin/settings/logs", shows: "Who approved what, and when." },
  { ticket: 3725, name: "settings-no-logbooks", path: "/portal/admin/settings/logs", shows: "No logbooks yet", kept: { "mock-logbooks": "none" } },
  { ticket: 3725, name: "entry-form", path: `${ITEM}/WEB-29`, shows: "Final design, second round", then: (page) => page.getByRole("button", { name: /^Add (entry|Sign-off)$/ }).first().click() },
  { ticket: 3736, name: "work-item-one-logbook", path: `${ITEM}/WEB-26`, shows: "Went through the wording with the store managers", height: 1500, tall: 3300 },
  { ticket: 3736, name: "work-item-without-entries", path: `${ITEM}/WEB-30`, shows: "Booking page on a phone", height: 1500, tall: 2900 },
  { ticket: 3736, name: "work-item-three-logbooks", path: `${ITEM}/WEB-29`, shows: "Final design, second round", height: 1500, tall: 2900 },
  { ticket: 3736, name: "work-item-long-logbook", path: `${ITEM}/WEB-31`, shows: "B-2026-0418", height: 1500, tall: 2500 },
];

const timeline: ApprovedState[] = [
  { ticket: 3735, name: "timeline-list", path: "/portal/projects/prj_web/timeline?view=log&range=7", shows: "January works for the desk.", height: 1500 },
  { ticket: 3735, name: "timeline-drawing", path: "/portal/projects/prj_web/timeline?view=time&range=7", shows: "January works for the desk.", height: 1500 },
  { ticket: 3735, name: "timeline-of-sub-projects", path: "/portal/projects/prj_acme/timeline?view=log&range=7", shows: "January works for the desk.", height: 1500 },
];

const typed = (text: string) => async (page: Page) => {
  await page.getByRole("searchbox", { name: "Search sites" }).fill(text);
};

const sites: ApprovedState[] = [
  { ticket: 3734, name: "sites-search", path: "/portal/sites", shows: "annual-report", then: typed("marketing") },
  { ticket: 3734, name: "sites-no-match", path: "/portal/sites", shows: "annual-report", then: typed("zebra") },
];

const DETAILS = "/portal/projects/prj_web/details";
const sheet = (page: Page) => page.getByRole("dialog");
const logbooksCard = (page: Page) => page.locator("[data-slot=card]").filter({ has: page.getByRole("heading", { name: "Logbooks", exact: true }) });

const closing: ApprovedState[] = [
  { ticket: 3737, name: "closed-details", path: DETAILS, shows: "Closed up to November 30", height: 2600, tall: 4200, part: logbooksCard },
  {
    ticket: 3737, name: "close-dialog", path: DETAILS, shows: "Closed up to November 30",
    then: async (page) => {
      await page.getByRole("button", { name: "Close days of Site visits" }).click();
      await expect(sheet(page).getByText(/entr(y|ies) up to November 30/)).toBeVisible();
    },
  },
  {
    ticket: 3737, name: "entry-on-a-closed-day", path: `${ITEM}/WEB-26`, shows: "Went through the wording with the store managers",
    then: async (page) => {
      await page.getByRole("button", { name: /^Add (entry|Time)$/ }).first().click();
      await sheet(page).getByLabel("Day").fill("2026-11-27");
      await sheet(page).getByLabel("Note").click();
      await expect(sheet(page).getByText("This day is closed.")).toBeVisible();
    },
  },
  { ticket: 3737, name: "closed-for-a-member", path: "/portal/projects/prj_survey/details", shows: "Closed up to November 30", height: 2600, tall: 4200, part: logbooksCard },
  { ticket: 3737, name: "closed-days-changed", path: DETAILS, shows: "Closed up to November 30", then: (page) => page.getByRole("button", { name: "Change the closed days of Time" }).click() },
];

const budgets: ApprovedState[] = [
  { ticket: 3738, name: "budget-notices", path: "/portal/feedback#notifications", shows: "The epic Booking launch has used 80%" },
  {
    ticket: 3738, name: "budget-percentages", path: "/portal/admin/settings/logs", shows: "Who approved what, and when.", height: 1700, tall: 3000,
    then: async (page) => {
      await page.getByRole("button", { name: /^Time/ }).first().click();
      await expect(page.getByText("Send a notification at")).toBeVisible();
    },
  },
  { ticket: 3738, name: "budget-emails", path: "/portal/settings", shows: "Budgets and goals", height: 1500, tall: 2400, part: (page) => page.locator("#emails") },
];

const group = (page: Page) => page.getByRole("region", { name: "Administrator requests" });
const openGroup = (page: Page) => page.getByRole("button", { name: /^Administrator requests/ }).click();

const requests: ApprovedState[] = [
  { ticket: 3710, name: "requests-of-nobody", path: "/portal/feedback#waiting", shows: "Administrator requests", height: 6000, tall: 9000, part: group, then: openGroup },
  { ticket: 3710, name: "request-handed-to-you", path: "/portal/feedback#waiting", shows: "Marcus Johnson handed this to you" },
  {
    ticket: 3710, name: "hand-to-somebody", path: "/portal/approvals/apr_call_one", shows: "Assigned to Administrators",
    then: async (page) => {
      await page.getByRole("button", { name: "Hand to…" }).click();
      await sheet(page).getByRole("combobox", { name: "Person" }).click();
      await expect(page.getByRole("option", { name: /Lisa Chang/ })).toBeVisible();
    },
  },
  { ticket: 3710, name: "request-of-nobody", path: "/portal/approvals/apr_call_one", shows: "Assigned to Administrators", tall: 1800 },
  { ticket: 3710, name: "request-that-waits-too-long", path: "/portal/approvals/apr_plan_rerun", shows: "Waiting on Marcus Johnson for 5 days", tall: 2400 },
  { ticket: 3710, name: "reminder-settings", path: "/portal/admin/settings/approvals-queue", shows: "Requests that wait on one person", height: 1400, tall: 2600 },
];

const REPORTS = "/portal/work#reports";
const chip = (name: string) => async (page: Page) => {
  await page.getByRole("group", { name: "Saved reports" }).getByRole("button", { name }).click();
  await expect(page.getByRole("heading", { name })).toBeVisible();
  await expect(page.getByRole("table").first()).toBeVisible();
};
const pickOne = async (page: Page, field: string, option: string) => {
  await page.getByRole("combobox", { name: new RegExp(`^${field}`) }).first().click();
  await page.getByRole("option", { name: option, exact: true }).click();
};
const HOME = JSON.stringify({ version: 1, last: 1, widgets: [
  { kind: "report", column: 0, width: 3, settings: { report: "rep_open", as: "table" } },
  { kind: "report", column: 3, width: 3, settings: { report: "rep_hours" } },
  { kind: "work", column: 0, width: 3 },
] });

const reports: ApprovedState[] = [
  { ticket: 3739, name: "report-of-work-items", path: REPORTS, shows: "Open work by department", height: 1000, tall: 1500, then: chip("Open work by department") },
  { ticket: 3739, name: "report-items-behind", path: REPORTS, shows: "Open work by department", height: 1100, tall: 1900, then: async (page) => { await chip("Open work by department")(page); await page.getByRole("button", { name: /^Stores, Blocked/ }).click(); await expect(page.getByRole("button", { name: "Close", exact: true })).toBeVisible(); } },
  { ticket: 3739, name: "report-changed", path: REPORTS, shows: "Open work by department", height: 1000, tall: 1500, then: async (page) => { await chip("Open work by department")(page); await pickOne(page, "Rows", "Assignee"); await expect(page.getByText("Changed, not saved")).toBeVisible(); } },
  { ticket: 3739, name: "report-save", path: REPORTS, shows: "Open work by department", then: async (page) => { await page.getByRole("button", { name: "Save report…" }).click(); await sheet(page).getByRole("textbox", { name: "Name" }).fill("Fees by month"); await sheet(page).getByText("The team of a project").click(); } },
  { ticket: 3739, name: "report-of-somebody-else", path: REPORTS, shows: "Open work by department", height: 1000, tall: 1500, then: chip("Website: hours by epic") },
  { ticket: 3739, name: "report-of-a-deleted-logbook", path: "/portal/work?log=visits-2025&rows=person#reports", shows: "This report is not available" },
  { ticket: 3739, name: "report-on-home", path: "/portal/", shows: "Open report", kept: { "mock-home": HOME }, height: 1000, tall: 1700 },
];

const moving = (folder: string, says: string) => async (page: Page) => {
  await page.getByRole("button", { name: `Actions for ${folder}` }).first().click();
  await page.getByRole("menuitem", { name: /^Move/ }).first().click();
  await sheet(page).getByRole("combobox", { name: "Folder" }).click();
  await page.getByRole("option", { name: /^templates/ }).first().click();
  await expect(sheet(page).getByText(says)).toBeVisible();
};

const folders: ApprovedState[] = [
  { ticket: 3730, name: "folder-too-large", path: "/portal/resources/lib/global", shows: "documentation", then: moving("documentation", "Move the folders in it one at a time") },
  { ticket: 3730, name: "folder-too-large-without-folders", path: "/portal/resources/lib/global", shows: "runbooks", then: moving("runbooks", "It has no folders in it") },
];

const AUTOMATION = "/portal/automations/au-blocked";
const events: ApprovedState[] = [
  { ticket: 3740, name: "project-event", path: `${AUTOMATION}/handlers?open=au-blocked-h1`, shows: "What the code reads", height: 1500, tall: 2400 },
  { ticket: 3740, name: "add-handler", path: `${AUTOMATION}/handlers`, shows: "What starts it", height: 1500, tall: 1700, then: async (page) => { await page.getByRole("button", { name: "Add handler…" }).click(); await expect(page.getByRole("menuitem", { name: /Project event/ })).toBeVisible(); } },
  {
    ticket: 3740, name: "new-project-event", path: `${AUTOMATION}/handlers`, shows: "What starts it", height: 1200, tall: 1500,
    then: async (page) => {
      await page.getByRole("button", { name: "Add handler…" }).click();
      await page.getByRole("menuitem", { name: /Project event/ }).click();
      await sheet(page).getByRole("combobox", { name: "Project" }).click();
      await page.getByRole("option", { name: /^Northwind website/ }).first().click();
      await sheet(page).getByText("Its state changes").click();
      await sheet(page).getByRole("button", { name: "Add condition" }).click();
    },
  },
  { ticket: 3740, name: "automations-of-a-project", path: DETAILS, shows: "Add up the travel costs", height: 2600, tall: 4600, part: (page) => page.getByRole("region", { name: /^Automations/ }) },
];

export const states: ApprovedState[] = [...comments, ...logbooks, ...timeline, ...sites, ...closing, ...budgets, ...requests, ...reports, ...folders, ...events, ...planning, ...discussions, ...desktop, ...connections, ...chats];
