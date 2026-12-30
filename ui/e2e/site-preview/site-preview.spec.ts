import { expect, test, type Page } from "@playwright/test";
import { given, signIn } from "../signIn";

// test/acceptance/issue_3706_test.go, issue_3707_test.go and issue_3708_test.go
// run these. SITE_NAME is a site the key manages, SITE_SAYS what a warning says
// and SITE_APPLICATION the application it is about.

const card = (page: Page, name: string) => page.getByRole("listitem").filter({ has: page.getByRole("heading", { name, exact: true }) }).first();

test("the card creates the preview again", async ({ page }) => {
  await signIn(page);
  await page.goto(`/portal/sites/${given("SITE_NAME")}`);
  const dev = card(page, "dev");
  await expect(dev.getByText("No preview available")).toBeVisible();
  await page.evaluate(() => { (window as { stays?: boolean }).stays = true; });
  await dev.getByRole("button", { name: "Create preview" }).click();
  const picture = dev.getByRole("img", { name: "Preview of the home page in dev" });
  await expect(picture).toBeVisible({ timeout: 90_000 });
  const first = await picture.getAttribute("src");

  await dev.getByRole("button", { name: /^More/ }).click();
  await page.getByRole("menuitem", { name: "Create preview again" }).click();
  await expect.poll(async () => (await picture.count()) ? picture.getAttribute("src") : first, { timeout: 90_000 }).not.toBe(first);
  await expect(picture).toBeVisible();
  expect(await page.evaluate(() => (window as { stays?: boolean }).stays), "without a reload").toBe(true);
});

test("the promote sheet says the application is behind", async ({ page }) => {
  await signIn(page);
  await page.goto(`/portal/sites/${given("SITE_NAME")}`);
  await card(page, "prod").getByRole("button", { name: /^Promote/ }).first().click();
  const sheet = page.getByRole("dialog");
  await expect(sheet.getByText("The application is behind")).toBeVisible();
  await expect(sheet.getByText(given("SITE_SAYS"))).toBeVisible();
  await expect(sheet.getByRole("button", { name: /^(Promote to prod|Request approval)/ })).toBeEnabled();
});

test("the card says the application is behind and leads to it", async ({ page }) => {
  await signIn(page);
  await page.goto(`/portal/sites/${given("SITE_NAME")}`);
  const prod = card(page, "prod");
  await expect(prod.getByText(given("SITE_SAYS"))).toBeVisible();
  await prod.getByRole("link", { name: "Open application" }).click();
  await expect(page).toHaveURL(new RegExp(`/portal/applications/${given("SITE_APPLICATION")}`));
  await expect(page.getByRole("heading", { name: given("SITE_APPLICATION") }).first()).toBeVisible();
});

test("the application shows prod as not released", async ({ page }) => {
  await signIn(page);
  await page.goto(`/portal/applications/${given("SITE_APPLICATION")}`);
  await expect(page.getByText("in dev, not in prod yet").first()).toBeVisible();
});
