import { ROW_LINK } from "./route-actions";
import { type Page } from "@playwright/test";
import type { ScreenshotRoute } from "./route-types";

// Home, the Inbox, Activity, Sessions, Calls and Approvals (#3305 to #3314,
// #3331, #3332): the pages a person's day starts with.

const INBOX = "/portal/feedback";
const press = (name: string | RegExp) => async (page: Page) => {
  await page.getByRole("main").getByRole("button", { name }).first().click();
};

/** Opens the first one in a list. */
const first = async (page: Page) => {
  await page.locator(ROW_LINK).first().click();
  await page.getByRole("heading", { level: 1 }).waitFor();
};

export const homeRoutes: ScreenshotRoute[] = [
  { slug: "home", path: "/portal/", category: "user", waitFor: "text=Waiting for you" },
  { slug: "chat", path: "/portal/chat", category: "user", waitFor: "text=Lunch at 12:30?" },
  { slug: "chat-of-a-project", path: "/portal/chat/prj_web", category: "user", waitFor: "text=I have the keys" },
  { slug: "chat-with-a-person", path: "/portal/chat/cht-marcus", category: "user", waitFor: "text=Thank you for the numbers" },
  { slug: "chat-thread", path: "/portal/chat/prj_web?thread=prj_web-m4", category: "user", waitFor: "text=They just called again." },
  { slug: "chat-about", path: "/portal/chat/prj_web?about=1", category: "user", waitFor: "text=Alert me about" },
  { slug: "chat-new-message", path: "/portal/chat?new=1", category: "user", waitFor: "role=dialog" },
  { slug: "home-edit", path: "/portal/", category: "user", waitFor: "text=Waiting for you", beforeCapture: press("Edit") },
  { slug: "home-settings", path: "/portal/", category: "user", waitFor: "text=Waiting for you", beforeCapture: press("Settings of Projects") },
  { slug: "home-add", path: "/portal/", category: "user", waitFor: "text=Waiting for you", beforeCapture: async (page) => {
    await press("Edit")(page);
    await press("Add widget")(page);
    await page.getByRole("dialog").getByText(/^Preview of/).waitFor();
  } },
  { slug: "feedback", path: INBOX, category: "user", waitFor: "text=Preview" },
  { slug: "inbox-request", path: INBOX, category: "user", beforeCapture: press("Preview") },
  { slug: "inbox-recent", path: `${INBOX}#recent`, category: "user", waitFor: "text=Q3 Regional Review" },
  { slug: "inbox-conversation", path: `${INBOX}?thread=thr-week#recent`, category: "user", waitFor: "role=dialog >> text=Open asset" },
  { slug: "inbox-general", path: `${INBOX}#general`, category: "user", waitFor: "text=The Monday refresh landed Tuesday again this week." },
  { slug: "inbox-new-post", path: `${INBOX}#general`, category: "user", beforeCapture: press("New post") },
  { slug: "inbox-notifications", path: `${INBOX}#notifications`, category: "user", waitFor: "text=Kept for" },
  { slug: "activity", path: "/portal/activity", category: "user", waitFor: "text=Slowest" },
  { slug: "my-sessions", path: "/portal/activity/sessions", category: "user", waitFor: ROW_LINK },
  { slug: "my-session-detail", path: "/portal/activity/sessions?f.saved=yes", category: "user", waitFor: ROW_LINK, beforeCapture: first },
  { slug: "my-calls", path: "/portal/activity/calls", category: "user", waitFor: ROW_LINK },
  { slug: "my-call-detail", path: "/portal/activity/calls?f.result=failed", category: "user", waitFor: ROW_LINK, beforeCapture: first },
  { slug: "admin-sessions", path: "/portal/admin/sessions", category: "admin", waitFor: ROW_LINK },
  { slug: "admin-session-detail", path: "/portal/admin/sessions?f.failed=yes", category: "admin", waitFor: ROW_LINK, beforeCapture: first },
  { slug: "admin-calls", path: "/portal/admin/calls", category: "admin", waitFor: ROW_LINK },
  { slug: "admin-call-detail", path: "/portal/admin/calls?f.review=waiting", category: "admin", waitFor: ROW_LINK, beforeCapture: first },
  { slug: "approvals", path: "/portal/approvals", category: "user", waitFor: ROW_LINK },
  { slug: "approval-request", path: "/portal/approvals/apr_release_store", category: "user", waitFor: "text=What happens when you approve" },
];
