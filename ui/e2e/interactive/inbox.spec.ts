import { test, expect, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// The Feedback section is the Inbox (#1798): one place for everything
// addressed to the reader, threads and notifications together.
//
// It was also the one portal page pinned to the viewport. AppShell scrolls the
// whole page in `main`; this page opened a `h-full` column and gave each tab
// panel its own `overflow-auto`, so three threads filled the screen and the tab
// strip never scrolled away. The Worklist went a level deeper -- a second tab
// strip under the first, with a second scroll region inside the first. Since
// #2907 Waiting on you is one list of everything that needs the reader.

const INBOX = "/portal/feedback";
const SETTINGS = "/portal/settings";

async function openInbox(page: Page): Promise<void> {
  await authenticate(page);
  await page.goto(INBOX);
  await expect(page.getByRole("tab", { name: /Waiting on you/ })).toBeVisible({ timeout: 20_000 });
}

/** Every scrollable element inside the page's main region. */
async function innerScrollers(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const main = document.querySelector("main");
    if (!main) return ["no main"];
    const bad: string[] = [];
    for (const el of main.querySelectorAll("*")) {
      const style = getComputedStyle(el);
      const scrolls = ["auto", "scroll"].includes(style.overflowY);
      if (!scrolls) continue;
      // A box that scrolls only because its content happens to exceed it is
      // still a second scroll region the reader has to find.
      if (el.scrollHeight > el.clientHeight + 1) {
        bad.push(`${el.tagName.toLowerCase()}.${el.className}`.slice(0, 120));
      }
    }
    return bad;
  });
}

test.describe("The section is the Inbox", () => {
  test("the bar and the page both name it", async ({ page }) => {
    await openInbox(page);
    await expect(page.getByRole("navigation", { name: "Sections" }).getByText("Inbox", { exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "Inbox", level: 1 })).toBeVisible();
  });

  test("no portal surface still calls it Feedback", async ({ page }) => {
    await openInbox(page);
    await expect(page.getByRole("navigation", { name: "Sections" }).getByText("Feedback", { exact: true })).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Feedback", level: 1 })).toHaveCount(0);
  });
});

test.describe("Everything the reader was told is in it", () => {
  test("the Notifications view lists them, newest first, and says how long they are kept", async ({ page }) => {
    await openInbox(page);
    await page.getByRole("tab", { name: /Notifications/ }).click();

    const rows = page.getByRole("list", { name: "Notifications" }).locator("li");
    await expect(rows.first()).toBeVisible();
    // The retention sentence sits under the list (#2906).
    await expect(page.getByText(/Notifications are kept for \d+ days\./)).toBeVisible();

    // One for one with what the endpoint returns for this caller.
    const served = await page.evaluate(async () => {
      const res = await fetch("/api/v1/portal/notifications?page=1&per_page=20");
      return (await res.json()) as { data: { subject: string }[] };
    });
    expect(served.data.length).toBeGreaterThan(0);
    await expect(rows).toHaveCount(served.data.length);
    await expect(rows.first()).toContainText(served.data[0]!.subject);
  });

  test("settings no longer carries the history, and says the Inbox gets everything", async ({ page }) => {
    await authenticate(page);
    await page.goto(SETTINGS);
    await expect(page.getByText("Recent notifications")).toHaveCount(0);
    // The preferences stay -- they are a setting, and choose only email.
    await expect(page.getByText(/Everything you are told/)).toBeVisible();
    await expect(page.getByText(/These choose which kinds are also emailed/)).toBeVisible();
  });
});

test.describe("It scrolls like the rest of the portal", () => {
  for (const tab of ["Waiting on you", "Recent", "General", "Notifications"]) {
    test(`the ${tab} view opens no scroll region of its own`, async ({ page }) => {
      await openInbox(page);
      await page.getByRole("tab", { name: new RegExp(tab) }).click();
      // Let the list settle before measuring.
      await page.waitForTimeout(400);
      expect(await innerScrollers(page)).toEqual([]);
    });
  }

  test("Waiting on you is one list, without a second row of tabs", async ({ page }) => {
    await openInbox(page);

    // One tab strip on the page: the Inbox's own.
    await expect(page.getByRole("tablist")).toHaveCount(1);

    // One list of everything that needs the reader, or the sentence saying
    // nothing does.
    await expect(
      page.getByRole("list", { name: "Waiting on you" }).or(page.getByText("Nothing is waiting on you")),
    ).toBeVisible();
  });

  test("a chip states which notifications are shown", async ({ page }) => {
    await openInbox(page);
    await page.getByRole("tab", { name: /Notifications/ }).click();
    // The chip reads "Unread" and its count; an unread row's name also
    // starts with "Unread", followed by its title.
    const unread = page.getByRole("button", { name: /^Unread\s*\d*$/ });
    await unread.click();
    await expect(unread).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByRole("button", { name: "All", exact: true })).toHaveAttribute("aria-pressed", "false");
  });
});
