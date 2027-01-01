import { expect, test, type Page } from "@playwright/test";
import { followRequests } from "../idle";

// Home on the real server (#3650 to #3653). test/acceptance/issue_3650_test.go
// and the three after it run each case and check what is stored.
//
// HOME_BASE_URL is the portal's origin and HOME_API_KEY the key of the person a
// case is run as. HOME_WIDGETS are the titles they see, "|" between them.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3650_test.go`);
  return v;
}

const widget = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const titles = (page: Page) => page.locator("[data-widget]:visible h2 > span:first-child").allTextContents();
const button = (page: Page, name: string | RegExp) => page.getByRole("button", { name, exact: typeof name === "string" });
const saved = (page: Page) => page.waitForResponse((r) => r.url().includes("/me/home") && r.request().method() !== "GET" && r.ok());

async function openHome(page: Page) {
  await page.goto("/portal/");
  await expect(page.getByRole("heading", { level: 1, name: "Home" })).toBeVisible();
  await expect(page.locator("[data-widget]").first()).toBeAttached();
}

async function settings(page: Page, name: string) {
  // By keyboard: a widget above that is still read moves the button from under the mouse.
  await button(page, `Settings of ${name}`).press("Enter");
  return page.getByRole("dialog", { name: `Settings of ${name}` });
}

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("HOME_API_KEY"));
  await button(page, "Sign in").click();
  await expect(key).toHaveCount(0);
});

test("shows the default", async ({ page }) => {
  await openHome(page);
  await expect.poll(() => titles(page)).toEqual(env("HOME_WIDGETS").split("|"));
});

test("welcomes a person who has nothing", async ({ page }) => {
  await openHome(page);
  await expect(page.getByText(env("HOME_WIDGETS"), { exact: true })).toBeVisible();
  await expect(page.locator("[data-widget]:visible")).toHaveCount(0);
});

test("a widget dragged to the top left stays there", async ({ page }) => {
  await openHome(page);
  await button(page, "Edit").click();
  const work = (await widget(page, "My work").boundingBox())!;
  const top = (await widget(page, "Waiting for you").boundingBox())!;
  const drag = async () => {
    await page.mouse.move(work.x + work.width / 2, work.y + 14);
    await page.mouse.down();
    await page.mouse.move(work.x, work.y - 60, { steps: 6 });
    await page.mouse.move(top.x + work.width / 2, top.y + 14, { steps: 12 });
    await expect(page.getByTestId("home-slot")).toBeVisible();
  };
  const before = await titles(page);
  await drag();
  await page.keyboard.press("Escape");
  await page.mouse.up();
  expect(await titles(page)).toEqual(before);
  await expect(button(page, "Undo")).toBeDisabled();

  await drag();
  await page.mouse.up();
  await expect.poll(async () => (await titles(page))[0]).toBe("My work");
  // For 50 ms after a drop the browser's click belongs to the drag and is not
  // passed on: a press that quick, which no hand makes, is made again.
  const done = saved(page);
  const editing = page.getByRole("heading", { level: 1, name: "Edit Home" });
  await expect(async () => {
    if (await editing.isVisible()) await button(page, "Done").click({ timeout: 1000 });
    await expect(editing).toHaveCount(0, { timeout: 2000 });
  }).toPass();
  await done;
  await page.reload();
  await expect.poll(async () => (await titles(page))[0]).toBe("My work");
  expect((await widget(page, "My work").boundingBox())!.x).toBeCloseTo(top.x, 0);
});

test("every move and width is made from the keyboard", async ({ page }) => {
  await openHome(page);
  await button(page, "Edit").press("Enter");
  await expect(page.getByRole("heading", { level: 1, name: "Edit Home" })).toBeFocused();
  const grip = button(page, "Move Calendar");
  const x = async () => (await widget(page, "Calendar").boundingBox())!.x;
  const from = await x();
  await grip.press("ArrowLeft");
  await expect(grip).toBeFocused();
  await expect.poll(x).toBeLessThan(from);
  await grip.press("ArrowDown");
  await expect(grip).toBeFocused();
  await expect(page.getByRole("status").filter({ hasText: /^Calendar: column 4 of 6, number \d of \d/ })).toBeAttached();
  await button(page, "Settings of Calendar").press("Enter");
  const panel = page.getByRole("dialog", { name: "Settings of Calendar" });
  await panel.getByRole("button", { name: "Full" }).press("Enter");
  await page.keyboard.press("Escape");
  await expect(button(page, "Settings of Calendar")).toBeFocused();
  const done = saved(page);
  await button(page, "Done").press("Enter");
  await done;
});

test("a reset shows the default, and comes back with Undo", async ({ page }) => {
  await openHome(page);
  await button(page, "Edit").click();
  const mine = await titles(page);
  await button(page, "Reset to default").click();
  expect(await titles(page)).not.toEqual(mine);
  await button(page, "Undo").click();
  await expect.poll(() => titles(page)).toEqual(mine);
  await button(page, "Reset to default").click();
  const done = saved(page);
  await button(page, "Done").click();
  await done;
});

test("settings are kept, and a widget is reset and removed with Undo", async ({ page }) => {
  await openHome(page);
  for (const name of await titles(page)) {
    const own = await settings(page, name);
    await expect(own.getByRole("button", { name: /^Reset this widget/ })).toHaveAttribute("aria-disabled", "true");
    await page.keyboard.press("Escape");
    await expect(button(page, `Settings of ${name}`)).toBeFocused();
  }
  const panel = await settings(page, "Projects");
  let done = saved(page);
  await panel.getByRole("button", { name: "8", exact: true }).click();
  await done;
  await page.reload();
  const again = await settings(page, "Projects");
  await expect(again.getByRole("button", { name: "8", exact: true })).toHaveAttribute("aria-pressed", "true");
  done = saved(page);
  await again.getByRole("button", { name: /^Reset this widget/ }).click();
  await done;
  done = saved(page);
  await button(page, "Undo").click();
  await done;
  await expect(again.getByRole("button", { name: "8", exact: true })).toHaveAttribute("aria-pressed", "true");
  done = saved(page);
  await again.getByRole("button", { name: "Remove from Home" }).click();
  await done;
  await expect(widget(page, "Projects")).toHaveCount(0);
  done = saved(page);
  await button(page, "Undo").click();
  await done;
  await expect(widget(page, "Projects")).toBeVisible();
});

test("a widget hidden while empty appears by itself", async ({ page }) => {
  await openHome(page);
  await expect(widget(page, env("HOME_WIDGETS"))).toBeVisible();
});

test("every widget can be added and kept", async ({ page }) => {
  const offered = env("HOME_WIDGETS").split("|");
  const requestsEnded = followRequests(page);
  await openHome(page);
  await button(page, "Edit").click();
  const asked: string[] = [];
  page.on("request", (r) => { if (r.url().includes("/api/v1/")) asked.push(new URL(r.url()).pathname); });
  await button(page, "Add widget").click();
  const window = page.getByRole("dialog", { name: "Add widget" });
  await expect(window.getByRole("button", { name: /^Add / })).toHaveCount(offered.length);
  await expect(window.getByText(/^Preview of/)).toBeVisible();
  await requestsEnded();
  expect(new Set(asked).size).toBeLessThanOrEqual(2);
  for (const name of offered) await window.getByRole("button", { name: `Add ${name}`, exact: true }).press("Enter");
  await window.getByRole("button", { name: "Close", exact: true }).press("Enter");
  await expect(button(page, "Add widget")).toBeFocused();
  for (const name of offered) await expect(widget(page, name).last()).toBeAttached();
  const done = saved(page);
  await button(page, "Done").click();
  await done;
  // Each reads without a failure.
  for (const name of offered) {
    const shown = widget(page, name).last();
    if (await shown.isVisible()) await shown.scrollIntoViewIfNeeded(); // One that is empty may be hidden.
  }
  await requestsEnded();
  await expect(page.locator("[data-widget]").getByRole("button", { name: "Try again" })).toHaveCount(0);
});
