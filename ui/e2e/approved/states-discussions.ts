import { expect, type Page } from "@playwright/test";

import type { ApprovedState } from "./states";

// The Discussions of a project (#3597). Sarah leads the website; as the analyst
// they only read it, and still take part in what is said.

const TOPICS = "/portal/projects/prj_web/discussions";
const ANSWERED = `${TOPICS}/tpc-closed-location`;

const sheet = (page: Page) => page.getByRole("dialog");
const LIST = "Can the reminder go out the evening before?";
const REPLY = "Answer by Priya Patel";

/** Opens the menu of what somebody replied. */
async function menuOf(page: Page, name: string) {
  await page.getByRole("article", { name: `Reply by ${name}` }).last().getByRole("button", { name: "More for this comment" }).click();
}

const listed: ApprovedState[] = [
  { ticket: 3597, name: "discussions-list", path: TOPICS, shows: LIST, height: 1100, tall: 2100 },
  { ticket: 3597, name: "discussions-list-viewer", path: TOPICS, shows: LIST, height: 1100, tall: 2100, kept: { "mock-persona": "analyst" } },
  { ticket: 3597, name: "discussions-list-one", path: TOPICS, shows: LIST, kept: { "mock-topics": "one" } },
  { ticket: 3597, name: "discussions-none", path: TOPICS, shows: "No topics yet", kept: { "mock-topics": "none" } },
  { ticket: 3597, name: "discussions-search-no-match", path: `${TOPICS}?q=stairs+elevator`, shows: "topics match" },
  { ticket: 3597, name: "discussions-search-match-closed", path: `${TOPICS}?q=group`, shows: "Photos of the locations" },
  { ticket: 3597, name: "discussions-closed", path: `${TOPICS}?f.show=closed`, shows: "Which photo goes on the first page?" },
  { ticket: 3597, name: "discussions-notify-me", path: TOPICS, shows: LIST, then: (page) => page.getByRole("button", { name: /^Notify me/ }).click() },
  { ticket: 3597, name: "discussions-not-loaded", path: TOPICS, shows: "The topics could not be loaded", kept: { "mock-topics": "fail" } },
];

const topics: ApprovedState[] = [
  { ticket: 3597, name: "topic-answered", path: ANSWERED, shows: "Answer by Priya Patel", height: 1900, tall: 3000 },
  { ticket: 3597, name: "topic-no-reply", path: `${TOPICS}/tpc-gift-cards`, shows: "Nobody has replied yet.", tall: 1300 },
  { ticket: 3597, name: "topic-closed", path: `${TOPICS}/tpc-first-photo`, shows: "This topic is closed", height: 1100, tall: 1700 },
  { ticket: 3597, name: "topic-from-an-assistant", path: `${TOPICS}/tpc-no-phone`, shows: "written with an assistant", tall: 1500 },
  { ticket: 3597, name: "topic-with-files", path: `${TOPICS}/tpc-photos`, shows: "Terms of the photographer.pdf", height: 1500, tall: 2400 },
  { ticket: 3597, name: "topic-viewer", path: `${TOPICS}/tpc-reminder`, shows: "Lisa Chang", tall: 1500, kept: { "mock-persona": "analyst" } },
  { ticket: 3597, name: "topic-menu", path: ANSWERED, shows: REPLY, then: (page) => page.getByRole("button", { name: "More actions for this topic" }).click() },
  { ticket: 3597, name: "topic-reply-menu", path: ANSWERED, shows: REPLY, height: 1300, tall: 1300, then: (page) => menuOf(page, "Lisa Chang") },
];

const forms: ApprovedState[] = [
  {
    ticket: 3597, name: "new-topic", path: `${TOPICS}?new=topic`, shows: "Post topic", tall: 1000,
    then: async (page) => {
      await sheet(page).getByRole("textbox", { name: /^Title/ }).fill("Which languages do we start with?");
      await sheet(page).getByRole("textbox", { name: "Message" }).fill("One in five bookings comes from a phone set to **Spanish**.\n\n- Do we start with both languages?\n- Who reads the Spanish texts before they go live?");
      await sheet(page).getByRole("combobox", { name: /Tags/ }).click();
      await page.getByRole("option", { name: /^words/ }).click();
      // On a phone the tags have a page of their own.
      const done = page.getByRole("button", { name: "Done", exact: true });
      if (await done.isVisible()) await done.click();
      else await sheet(page).getByRole("textbox", { name: "Message" }).click();
      await expect(page.getByRole("option")).toHaveCount(0);
    },
  },
  { ticket: 3597, name: "make-a-work-item", path: ANSWERED, shows: REPLY, then: async (page) => { await menuOf(page, "Lisa Chang"); await page.getByRole("menuitem", { name: "Make a work item…" }).click(); } },
  { ticket: 3597, name: "edit-topic", path: ANSWERED, shows: REPLY, then: async (page) => { await page.getByRole("button", { name: "More actions for this topic" }).click(); await page.getByRole("menuitem", { name: "Edit title and tags…" }).click(); } },
  { ticket: 3597, name: "delete-topic", path: ANSWERED, shows: REPLY, then: async (page) => { await page.getByRole("button", { name: "More actions for this topic" }).click(); await page.getByRole("menuitem", { name: "Delete topic…" }).click(); } },
];

// Drawn after the approval of 2026-12-31.
const pictures: ApprovedState[] = [
  { ticket: 3755, name: "work-item-with-a-picture", path: "/portal/projects/prj_web/work/WEB-21", shows: "Every line of it needs its Spanish words.", height: 1300, tall: 2200 },
];

export const discussions: ApprovedState[] = [...listed, ...topics, ...forms, ...pictures];
