import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/schedules");
  await page.getByRole("heading", { name: "Schedules", exact: true }).waitFor();
});

test("the next five runs are always on screen and follow every choice", async ({ page }) => {
  const form = page.getByRole("form", { name: "New schedule" });
  const answer = form.getByRole("group", { name: "When it will run" });
  await expect(answer).toContainText("Weekdays at 8:00 AM, Chicago time.");
  await expect(answer.getByRole("listitem")).toHaveCount(5);
  await expect(answer).toContainText("0 8 * * 1-5");

  await form.getByRole("button", { name: "Friday" }).click();
  await expect(answer).toContainText("0 8 * * 1,2,3,4");
  await expect(answer).not.toContainText("Friday");
  await expect(answer.getByRole("listitem")).toHaveCount(5);

  await form.getByLabel("Time", { exact: true }).fill("4:30 pm");
  await form.getByLabel("Time", { exact: true }).press("Tab");
  await expect(answer).toContainText("30 16 * * 1,2,3,4");
  await form.getByRole("button", { name: "Add the schedule" }).click();
  await expect(form.getByText("Saved 30 16 * * 1,2,3,4")).toBeVisible();
});

test("a schedule in another zone says the reader's time beside each run", async ({ page }) => {
  const answer = page.getByRole("form", { name: "Far away" }).getByRole("group", { name: "When it will run" });
  await expect(answer).toContainText("Tokyo time");
  await expect(answer.getByRole("listitem").first()).toContainText("for you");
});

test("a wrong expression is explained, is not saved and gets the cursor", async ({ page }) => {
  const form = page.getByRole("form", { name: "Wrong expression" });
  await form.getByRole("button", { name: "Add the schedule" }).click();
  const field = form.getByLabel("Cron expression");
  await expect(field).toBeFocused();
  await expect(field).toHaveAttribute("aria-invalid", "true");
  await expect(form).toContainText("The hour is 25. It goes from 0 to 23.");
  await expect(form.getByText(/^Saved/)).toHaveCount(0);

  await field.fill("0 23 * * *");
  await expect(form.getByRole("group", { name: "When it will run" })).toContainText("Every day at 11:00 PM");
});

test("a removed time gives the cursor to one that is left", async ({ page }) => {
  const form = page.getByRole("form", { name: "New schedule" });
  await form.getByRole("button", { name: "Add a time" }).click();
  await expect(form.getByLabel("Time 2")).toBeFocused();
  await form.getByRole("button", { name: /^Take out/ }).last().click();
  await expect(form.getByLabel("Time", { exact: true })).toBeVisible();
  const lost = await page.evaluate(() => document.activeElement === document.body);
  expect(lost).toBe(false);
});

test("the drawing and the list hold the same runs, and a row opens to words", async ({ page }) => {
  const day = page.locator('[data-specimen="What runs when: a day"]');
  const row = day.getByRole("button", { name: /^Nightly store report/ });
  await row.focus();
  await page.keyboard.press("Enter");
  await expect(row).toHaveAttribute("aria-expanded", "true");
  await expect(day.getByText("2:00 AM", { exact: true })).toBeVisible();
  await expect(day.getByRole("button", { name: "Open the automation" })).toBeVisible();

  await day.getByRole("button", { name: "List" }).click();
  await expect(day.getByText("Now, 4:10 PM")).toBeVisible();
  await expect(day.getByRole("button", { name: "Nightly store report" })).toBeVisible();
});

test("the ones that share a minute can be shown alone, and the cursor stays", async ({ page }) => {
  const day = page.locator('[data-specimen="What runs when: a day"]');
  await day.getByRole("button", { name: "Show them" }).click();
  const only = day.getByRole("button", { name: /^Only 8:00 AM/ });
  await expect(only).toBeFocused();
  await expect(day.locator("li > button[aria-expanded]")).toHaveCount(4);
  await page.keyboard.press("Enter");
  await expect(day.getByRole("button", { name: "Show them" })).toBeFocused();
});

test("the rest of a long week is reached step by step", async ({ page }) => {
  const week = page.locator('[data-specimen="200 of them in a week"]');
  await expect(week.locator("li > button[aria-expanded]")).toHaveCount(25);
  await week.getByRole("button", { name: /^Show more/ }).click();
  await expect(week.locator("li > button[aria-expanded]")).toHaveCount(75);
  await expect(week.locator("li > button[aria-expanded]").nth(25)).toBeFocused();
  await week.getByRole("searchbox").fill("store 007");
  await expect(week.locator("li > button[aria-expanded]")).toHaveCount(1);
});

test("on a phone the list comes first", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  const day = page.locator('[data-specimen="What runs when: a day"]');
  await expect(day.getByRole("button", { name: "List" })).toHaveAttribute("aria-pressed", "true");
  await expect(day.getByText("Now, 4:10 PM")).toBeVisible();
});
