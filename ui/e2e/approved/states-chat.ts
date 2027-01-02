import { expect, type Page } from "@playwright/test";

import type { ApprovedState } from "./states";

// The page Chat and the chat in a project (#3602), chats between people (#3603), and
// the channels (#3768).

const CHAT = "/portal/chat";
const WEBSITE = `${CHAT}/prj_web`;
const MARCUS = `${CHAT}/cht-marcus`;
const TAB = "/portal/projects/prj_web/discussions/chat";
const LAST = "Which door do they use?";
const ASKED = "When are you getting to the export fix?";
const DARK = { "mcp-portal-theme": "dark" };

const field = (page: Page) => page.getByRole("textbox", { name: /^(Message to|Write a reply)/ }).last();
const messageOf = (page: Page, text: string) => page.getByRole("article").filter({ hasText: text }).last();

async function write(page: Page, text: string) {
  await field(page).fill(text);
  await page.getByRole("button", { name: "Send", exact: true }).click();
}

const messages = (page: Page) => page.locator('[role="log"][aria-label="Messages"]');

/** Nothing in the chat moves for a third of a second. */
const holdsStill = (page: Page) =>
  messages(page).evaluate((log) => new Promise<void>((done) => {
    let was = "";
    let since = 0;
    const look = (now: number) => {
      const is = `${log.scrollTop} ${log.scrollHeight} ${log.clientHeight}`;
      if (is !== was) [was, since] = [is, now];
      if (now - since > 333) done();
      else requestAnimationFrame(look);
    };
    requestAnimationFrame(look);
  }));

/**
 * The picture of the chat and the names of whom it names are there. Before that the
 * messages still move, and a press that misses scrolls them somewhere else.
 */
async function drawn(page: Page) {
  const log = messages(page);
  await expect.poll(() => log.locator("img").evaluateAll((all) => all.length > 0 && all.every((i) => (i as HTMLImageElement).complete && (i as HTMLImageElement).naturalWidth > 0))).toBe(true);
  await expect(log.getByText(/@\S+@/)).toHaveCount(0);
  await holdsStill(page);
}

/** The end of the chat is on the screen, so what is new in it will be read. */
const showsEnd = (page: Page) =>
  messages(page).evaluate((log) => log.checkVisibility() && log.querySelector("[data-message]") !== null && log.scrollHeight - log.scrollTop - log.clientHeight < 24);

/** What is new was read, and the page knows of it: until then its counts are those of before. */
async function isRead(page: Page) {
  if (!(await showsEnd(page))) return true;
  const sent = await page.requests();
  const read = sent.findLastIndex((r) => r.method() === "PUT" && r.url().endsWith("/read"));
  const asked = sent.slice(read + 1).filter((r) => r.method() === "GET" && r.url().includes("/portal/chats"));
  const answers = await Promise.all(asked.map((r) => r.response()));
  if (read >= 0) return answers.length > 0;
  const chat = answers.filter((a) => a && /\/chats\/[^/?]+$/.test(a.url())).pop();
  return ((await chat?.json()) as { unread?: number } | undefined)?.unread === 0;
}

/** A chat that is open, once what comes by itself has come. */
const opened = ({ then, ...state }: ApprovedState): ApprovedState => ({
  ...state,
  then: async (page) => {
    await holdsStill(page);
    await expect.poll(() => isRead(page), { timeout: 15_000 }).toBe(true);
    await holdsStill(page);
    await then?.(page);
  },
});

async function menuOf(page: Page, text: string) {
  await drawn(page);
  await messageOf(page, text).hover();
  await messageOf(page, text).getByRole("button", { name: "More for this message" }).click();
  await expect(page.getByRole("menu")).toBeVisible();
}

const search = (words: string) => async (page: Page) => {
  await page.getByRole("searchbox", { name: "Find a channel, person or message" }).fill(words);
  await expect(page.getByRole("region", { name: "Messages" })).toBeVisible();
};

/** The list beside General, which is open until something is chosen. On a phone it is the list alone. */
const beside = ({ then, ...state }: ApprovedState): ApprovedState => ({
  ...state,
  then: async (page) => {
    if ((page.viewportSize()?.width ?? 0) >= 768) {
      await expect(messages(page)).toBeVisible();
      await holdsStill(page);
      await expect.poll(() => isRead(page), { timeout: 15_000 }).toBe(true);
    }
    await then?.(page);
  },
});

const PEOPLE = "Emily, Kevin";

const list: ApprovedState[] = [
  { ticket: 3768, name: "chat-first-day", path: CHAT, shows: "Supplier onboarding", kept: { "mock-chats": "empty" } },
  { ticket: 3602, name: "chat-list", path: CHAT, shows: PEOPLE },
  { ticket: 3602, name: "chat-list-dark", path: CHAT, shows: PEOPLE, kept: DARK },
  { ticket: 3602, name: "chat-list-none", path: CHAT, shows: "You are not on a project yet.", kept: { "mock-chats": "alone" } },
  { ticket: 3602, name: "chat-list-one", path: CHAT, shows: "Marcus Johnson", kept: { "mock-chats": "one" } },
  { ticket: 3602, name: "chat-list-many", path: CHAT, shows: "Store 001", kept: { "mock-chats": "many" } },
  { ticket: 3602, name: "chat-list-longest", path: CHAT, shows: "The opening of the new location", kept: { "mock-chats": "longest" } },
  { ticket: 3602, name: "chat-list-not-loaded", path: CHAT, shows: "could not be loaded", kept: { "mock-chats": "list-failed" } },
  { ticket: 3602, name: "chat-search", path: CHAT, shows: PEOPLE, then: search("keys") },
  { ticket: 3768, name: "chat-search-channels", path: CHAT, shows: PEOPLE, then: search("st") },
  { ticket: 3603, name: "chat-search-people", path: CHAT, shows: PEOPLE, then: async (page) => { await search("da")(page); await expect(page.getByRole("button", { name: /David Park/ })).toBeVisible(); } },
  { ticket: 3602, name: "chat-search-no-match", path: CHAT, shows: PEOPLE, then: async (page) => { await search("elevator")(page); await expect(page.getByText("No message holds")).toBeVisible(); } },
  { ticket: 3603, name: "chat-list-without-people", path: CHAT, shows: "Chats between people are turned off here.", kept: { "mock-chats": "off" } },
  { ticket: 3603, name: "chat-new-message", path: `${CHAT}?new=1`, shows: "Write a message" },
];

const inGeneral: ApprovedState[] = [
  { ticket: 3768, name: "chat-general", path: `${CHAT}/general`, shows: "The office is closed on Monday." },
  { ticket: 3768, name: "chat-general-about", path: `${CHAT}/general?about=1`, shows: "Everyone with an account here is in General." },
];

const ofProject: ApprovedState[] = [
  { ticket: 3602, name: "chat-project", path: WEBSITE, shows: LAST },
  { ticket: 3602, name: "chat-project-dark", path: WEBSITE, shows: LAST, kept: DARK },
  { ticket: 3602, name: "chat-project-message-menu", path: WEBSITE, shows: LAST, then: (page) => menuOf(page, "The photographer comes with the lights") },
  { ticket: 3602, name: "chat-project-own-message-menu", path: WEBSITE, shows: LAST, then: (page) => menuOf(page, "They look great") },
  { ticket: 3602, name: "chat-project-writing", path: WEBSITE, shows: "are writing", kept: { "mock-chats": "writing" } },
  { ticket: 3602, name: "chat-project-draft", path: WEBSITE, shows: LAST, then: (page) => field(page).fill("The one on **Mill Street**. It is open from 7:00.\n\nRing twice.") },
  { ticket: 3602, name: "chat-project-change", path: WEBSITE, shows: LAST, then: async (page) => { await menuOf(page, "They look great"); await page.getByRole("menuitem", { name: "Change" }).click(); } },
  { ticket: 3602, name: "chat-project-not-sent", path: WEBSITE, shows: LAST, kept: { "mock-chats": "refused" }, then: async (page) => { await write(page, "The one on Mill Street."); await expect(page.getByText(/^Not sent: /)).toBeVisible(); } },
  { ticket: 3602, name: "chat-project-waits", path: WEBSITE, shows: LAST, kept: { "mock-chats": "waiting" }, then: async (page) => { await write(page, "The one on Mill Street."); await expect(page.getByText("Waiting to be sent")).toBeVisible(); } },
  { ticket: 3602, name: "chat-project-thread", path: `${WEBSITE}?thread=prj_web-m4`, shows: "They just called again." },
  { ticket: 3602, name: "chat-project-new-reply", path: WEBSITE, shows: "1 new reply", kept: { "mock-chats": "replied" } },
  { ticket: 3602, name: "chat-project-thread-new-reply", path: WEBSITE, shows: "1 new reply", kept: { "mock-chats": "replied" }, then: async (page) => { await drawn(page); await page.getByRole("button", { name: "1 new reply" }).click(); await expect(page.getByRole("complementary", { name: "Thread" }).getByRole("separator", { name: "New" })).toBeVisible(); } },
  { ticket: 3602, name: "chat-project-about", path: `${WEBSITE}?about=1`, shows: "Alert me about", height: 1100, tall: 1300 },
  { ticket: 3602, name: "chat-project-archived", path: WEBSITE, shows: "This project is archived", kept: { "mock-chats": "archived" } },
  { ticket: 3602, name: "chat-project-longest", path: WEBSITE, shows: "with everything that has to be ready", kept: { "mock-chats": "longest" } },
  { ticket: 3602, name: "chat-project-many", path: WEBSITE, shows: "Lisa Chang", kept: { "mock-chats": "many" } },
  { ticket: 3602, name: "chat-project-not-loaded", path: WEBSITE, shows: "The messages could not be loaded", kept: { "mock-chats": "failed" } },
  { ticket: 3602, name: "chat-project-nothing-yet", path: `${CHAT}/prj_acme`, shows: "The channel of the" },
  { ticket: 3602, name: "chat-project-make-a-topic", path: WEBSITE, shows: LAST, tall: 1000, then: async (page) => { await menuOf(page, "The photographer comes with the lights"); await page.getByRole("menuitem", { name: /^Make a topic of it/ }).click(); await expect(page.getByRole("dialog")).toBeVisible(); } },
];

const inProject: ApprovedState[] = [
  { ticket: 3602, name: "project-chat", path: TAB, shows: LAST },
  { ticket: 3602, name: "project-chat-thread", path: `${TAB}?thread=prj_web-m4`, shows: "They just called again." },
  { ticket: 3602, name: "project-chat-longest", path: TAB, shows: LAST, kept: { "mock-chats": "longest" } },
];

const people: ApprovedState[] = [
  { ticket: 3603, name: "chat-person", path: MARCUS, shows: ASKED },
  { ticket: 3603, name: "chat-person-dark", path: MARCUS, shows: ASKED, kept: DARK },
  { ticket: 3603, name: "chat-person-about", path: `${MARCUS}?about=1`, shows: "Alert me about" },
  { ticket: 3603, name: "chat-person-left", path: `${CHAT}/cht-olivia`, shows: "All my notes are in Resources." },
  { ticket: 3603, name: "chat-people", path: `${CHAT}/cht-lunch`, shows: "Lunch at 12:30?" },
  { ticket: 3603, name: "chat-person-longest", path: `${CHAT}/cht-long`, shows: "I went through the whole list", kept: { "mock-chats": "longest" } },
];

export const chats: ApprovedState[] = [...list.map(beside), ...[...inGeneral, ...ofProject, ...inProject, ...people].map(opened)];
