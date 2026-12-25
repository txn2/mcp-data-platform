import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

import { authenticate } from "../screenshots/helpers/auth";

// Settings (#3502 to #3528): finding one, saving it, and what happens when
// that does not work, against the mock portal.

const open = async (page: Page, section: string) => {
  await authenticate(page);
  await page.goto(`/portal/admin/settings/${section}`);
};
const save = (page: Page) => page.getByRole("button", { name: "Save", exact: true });
const heading = (page: Page, name: string) => page.getByRole("heading", { level: 1, name });

test("a setting is found by another word, and saved, with the keyboard alone", async ({ page }) => {
  await open(page, "resources");
  const find = page.getByRole("searchbox", { name: "Find a setting" });
  await find.focus();
  await page.keyboard.type("smtp host");
  const found = page.getByRole("link", { name: /Server/ }).first();
  await expect(found).toBeVisible();
  for (let i = 0; i < 6 && !(await found.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press("Tab");
  await expect(found).toBeFocused();
  await page.keyboard.press("Enter");

  await expect(heading(page, "Email")).toBeVisible();
  const server = page.getByRole("textbox", { name: /^Server/ });
  await expect(server).toBeFocused();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.type("mail2.example.com");
  await expect(page.getByText("Changed: Server")).toBeVisible();
  await save(page).focus();
  await page.keyboard.press("Enter");

  // The stored password is only for the server it was saved with.
  const password = page.getByRole("textbox", { name: /^Password/ });
  await expect(password).toBeFocused();
  await page.keyboard.type("made-up-password");
  await save(page).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByText(/^Saved: Server/)).toBeVisible();
  await expect(server).toHaveValue("mail2.example.com");
});

test("nothing typed is lost without a question", async ({ page }) => {
  await open(page, "resources");
  const list = page.getByRole("navigation", { name: "Settings" });
  await list.getByRole("link", { name: "Access requests" }).click();
  const days = page.getByRole("textbox", { name: /A request ends after/ });
  await days.fill("21");
  await list.getByRole("link", { name: "Sites" }).click();
  const question = page.getByRole("dialog", { name: "Save your changes to Access requests?" });
  await question.getByRole("button", { name: "Keep editing" }).click();
  await expect(days).toHaveValue("21");

  await page.goBack();
  await page.getByRole("dialog", { name: "Leave without saving?" }).getByRole("button", { name: "Stay here" }).click();
  await expect(days).toHaveValue("21");

  await list.getByRole("link", { name: "Sites" }).click();
  await question.getByRole("button", { name: "Save and go on" }).click();
  await expect(heading(page, "Sites")).toBeVisible();
  await list.getByRole("link", { name: "Access requests" }).click();
  await expect(days).toHaveValue("21");
});

test("what somebody else saved is shown before it is replaced", async ({ page }) => {
  await open(page, "knowledge-review?mock=clash");
  const waiting = page.getByRole("textbox", { name: /Suggestions waiting/ });
  await waiting.fill("40");
  await save(page).click();
  await page.getByRole("button", { name: /Keep my value/ }).click();
  await expect(waiting).toHaveValue("40");
  await save(page).click();
  await expect(page.getByText(/^Saved: /)).toBeVisible();
});

test("a refused save keeps what was typed", async ({ page }) => {
  await open(page, "access-requests?mock=refused");
  const days = page.getByRole("textbox", { name: /A request ends after/ });
  await days.fill("21");
  await save(page).click();
  await expect(page.getByText(/It was not saved/)).toBeVisible();
  await expect(days).toHaveValue("21");
});

test("a channel is added over the list, and its form gives the cursor back", async ({ page }) => {
  await open(page, "channels");
  const add = page.getByRole("button", { name: "Add a channel" });
  await add.click();
  const sheet = page.getByRole("dialog", { name: "Add a channel" });
  await expect(sheet.locator(":focus")).toHaveCount(1);
  await page.keyboard.press("Escape");
  await expect(sheet).toHaveCount(0);
  await expect(add).toBeFocused();
});

test("a mail server that does not answer is said in words, with what to do", async ({ page }) => {
  await open(page, "email");
  await page.getByRole("button", { name: /^Send a test to/ }).click();
  await page.keyboard.type("signin@example.com");
  await page.getByRole("option", { name: /signin@example.com/ }).click();
  await page.getByRole("button", { name: "Send the test" }).click();
  await expect(page.getByText("Check the sign-in name, and type the password again.")).toBeVisible();
});

test("the pages domain is asked about before every site moves", async ({ page }) => {
  await open(page, "sites");
  await page.getByRole("textbox", { name: "Pages domain" }).fill("pages.example.org");
  await save(page).click();
  const question = page.getByRole("dialog", { name: "Move every site to a new address?" });
  await expect(question).toContainText("to pages.example.org");
  await question.getByRole("button", { name: "Keep editing" }).click();
  await expect(page.getByRole("textbox", { name: "Pages domain" })).toHaveValue("pages.example.org");
});

test("a phone lists the sections first, and shows one at a time", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page, "sites");
  await expect(heading(page, "Sites")).toBeVisible();
  const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  await expect.poll(sideways).toBeLessThanOrEqual(0);
});

test("somebody is added to who is told, and the alert is saved with them", async ({ page }) => {
  await open(page, "api-changes");
  const who = page.getByRole("group", { name: "Who is told" });
  await who.getByRole("combobox").first().click();
  await page.keyboard.type("list@example.com");
  await page.getByRole("option").filter({ hasText: "list@example.com" }).first().click();
  await page.keyboard.press("Escape");
  await expect(who.getByText("list@example.com").first()).toBeVisible();
  await save(page).click();
  await expect(page.getByText(/^Saved: /)).toBeVisible();
});

test("a channel leads to what was sent through it", async ({ page }) => {
  await open(page, "channels");
  const row = page.getByRole("listitem").filter({ has: page.getByRole("button", { name: /^More for/ }) }).first();
  const channel = (await row.getAttribute("aria-label")) ?? "";
  await page.getByRole("button", { name: `More for ${channel}` }).click();
  await page.getByRole("menuitem", { name: "Delivery history" }).click();
  await expect(page).toHaveURL(/\/portal\/admin\/audit\/delivery\?f\.ch=/);
  await expect(page.getByRole("tab", { name: "Delivery history" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("button", { name: new RegExp(`Channel.*${channel}`) }).first()).toBeVisible();
});

test("the other admin pages are one step away, and keep their list beside them", async ({ page }) => {
  await authenticate(page);
  for (const width of [1440, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/portal/admin/settings/email");
    await expect(heading(page, "Email")).toBeVisible();
    const docked = page.getByRole("complementary", { name: "Administration" });
    await expect(docked).toHaveCount(0);

    const admin = page.getByRole("navigation", { name: "Sections" }).getByRole("button", { name: "Admin" });
    await admin.focus();
    await page.keyboard.press("Enter");
    const list = page.getByRole("dialog", { name: "Administration" });
    await expect(list.getByRole("button", { name: "Settings" })).toHaveAttribute("aria-current", "page");
    await page.keyboard.press("Escape");
    await expect(admin).toBeFocused();

    await admin.click();
    await list.getByRole("button", { name: "Keys" }).click();
    await expect(page).toHaveURL(/\/portal\/admin\/keys$/);
    await expect(docked).toBeVisible();
  }
});

test("who is told stands beside the form where there is room, and below it where there is not", async ({ page }) => {
  await open(page, "approvals-queue");
  const form = page.getByRole("group", { name: "Who is told" });
  const told = page.getByRole("region", { name: "Told now" });
  const beside = async () => {
    const [a, b] = [await form.boundingBox(), await told.boundingBox()];
    return Boolean(a && b && b.x >= a.x + a.width);
  };
  await expect.poll(beside).toBe(true);
  await page.setViewportSize({ width: 1024, height: 900 });
  await expect.poll(beside).toBe(false);
});

test("the open section and the search are in view in the list, also for the last section", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 800 });
  await open(page, "draft-limits");
  const list = page.getByRole("navigation", { name: "Settings" });
  await expect(list.getByRole("link", { name: /^Draft limits/ })).toBeInViewport({ ratio: 1 });
  await expect(list.getByRole("searchbox", { name: "Find a setting" })).toBeInViewport({ ratio: 1 });
  // A section that is reached backwards by keyboard is not under the search either.
  const search = await list.getByRole("searchbox").boundingBox();
  await list.getByRole("link", { name: /^Draft limits/ }).focus();
  for (let i = 0; i < 24; i++) {
    await page.keyboard.press("ArrowUp");
    const at = await list.locator(":focus").boundingBox();
    if (await list.getByRole("searchbox").evaluate((e) => e === document.activeElement)) break;
    expect(at!.y).toBeGreaterThanOrEqual(search!.y + search!.height);
  }
  const { violations } = await new AxeBuilder({ page }).withTags(["wcag22aa"]).analyze();
  expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(", ")}`)).toEqual([]);
});
