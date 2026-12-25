import { expect, test, type Page } from "@playwright/test";
import { failing, fitsPhone, openAdmin } from "./helpers/access";

// Personas (#3479 to #3483): what a group of people can use, and what a
// change gives and takes before it is saved.

const bar = (page: Page) => page.getByRole("region", { name: "Changes that are not saved" });
const choose = (page: Page, group: string, choice: string) => page.getByRole("radiogroup", { name: group }).getByText(choice, { exact: true }).click();

test("a persona is copied, and starts with the rules of the other one", async ({ page }) => {
  await openAdmin(page, "personas", "Personas");
  await page.getByRole("button", { name: "Actions for Data Engineer" }).click();
  await page.getByRole("menuitem", { name: "Make a copy…" }).click();
  await page.getByLabel(/^Name/).fill("Night shift");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Night shift", level: 1 })).toBeVisible();
  await expect(page).toHaveURL(/personas\/night-shift$/);
  await expect(page.getByText("9 of 24").first()).toBeVisible();
});

test("a denied tool says what is lost, and is saved by keyboard", async ({ page }) => {
  await openAdmin(page, "personas/data-engineer/tools", "Data Engineer");
  await page.getByRole("button", { name: /^Databases/ }).press("Enter");
  await choose(page, "Rule for Browse the warehouse", "Deny");
  await expect(bar(page)).toContainText("Not saved yet: 1 tool less for up to 2 people");
  await bar(page).getByRole("button", { name: "Show what changes" }).click();
  await expect(bar(page).getByText("Browse the warehouse")).toBeVisible();
  await page.keyboard.press("ControlOrMeta+s");
  await expect(bar(page)).toHaveCount(0);
  await page.goto("/portal/admin/personas/data-engineer/tools");
  await expect(page.getByRole("heading", { name: "Data Engineer", level: 1 })).toBeVisible();
});

test("a choice does not move the page away under the reader", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "personas/data-engineer/tools", "Data Engineer");
  await page.getByRole("button", { name: /^Databases/ }).click();
  await choose(page, "Rule for Browse the warehouse", "Deny");
  await expect(bar(page).getByRole("button", { name: "Save" })).toBeInViewport();
  await expect(page.getByRole("navigation").getByText("Projects").first()).toBeInViewport();
  expect(await page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => getComputedStyle(e).overflowY === "hidden" && e.clientHeight > 300 && e.scrollTop > 0).length)).toBe(0);
});

test("leaving with changes asks first", async ({ page }) => {
  await openAdmin(page, "personas/data-engineer/portal", "Data Engineer");
  await choose(page, "Knowledge", "No access");
  await expect(page.getByText("No longer: Knowledge")).toBeVisible();
  await page.getByRole("tab", { name: "People" }).or(page.getByRole("link", { name: "People", exact: true })).first().click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByText("No longer: Knowledge")).toBeVisible();
});

test("rules that were not saved stay on the page and say so", async ({ page }) => {
  await failing(page, "PATCH", "/personas/data-engineer");
  await openAdmin(page, "personas/data-engineer/api", "Data Engineer");
  await page.getByRole("radiogroup", { name: /acme-billing-api/ }).first().getByText("Only reading", { exact: true }).click();
  await bar(page).getByRole("button", { name: "Save" }).click();
  await expect(bar(page)).toContainText("The rules were not saved.");
  await expect(bar(page)).toContainText("Your changes are still here.");
  await expect(bar(page)).toContainText("Not saved yet: acme-billing-api: 6 operations less");
});

test("every part of a persona fits a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAdmin(page, "personas", "Personas");
  await fitsPhone(page);
  for (const tab of ["", "/people", "/instructions", "/tools", "/api", "/portal"]) {
    await page.goto(`/portal/admin/personas/data-engineer${tab}`);
    await expect(page.getByRole("heading", { name: "Data Engineer", level: 1 })).toBeVisible();
    await fitsPhone(page);
  }
});

test("the question before a persona is deleted starts on the answer that keeps it", async ({ page }) => {
  await openAdmin(page, "personas");
  await page.getByRole("button", { name: "Actions for Seasonal staff" }).press("Enter");
  await page.getByRole("menuitem", { name: "Delete…" }).press("Enter");
  const ask = page.getByRole("dialog", { name: /^Delete/ });
  await expect(ask).toContainText("loses it. They have or get another one.");
  await expect(ask.getByRole("button", { name: "Keep it" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ask).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Actions for Seasonal staff" })).toBeFocused();
});

test("a link inside a sentence is as high as a finger, and leaves the lines where they are", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  for (const [path, title, role, name] of [
    ["personas", "Personas", "link", "Change this in Settings"],
    ["keys", "Keys", "button", /^Show them: \d+ keys do not work$/],
  ] as const) {
    await openAdmin(page, path, title);
    const link = page.getByRole("main").getByRole(role, { name });
    const { area, line, tallest } = await link.evaluate((el) => {
      const text = el.parentElement!;
      const range = document.createRange();
      range.selectNodeContents(text);
      const words = [...range.getClientRects()].filter((r) => r.height < 30).map((r) => Math.round(r.top + r.height / 2));
      const rows = [...new Set(words)].sort((a, b) => a - b).filter((y, i, all) => i === 0 || y - all[i - 1]! > 4);
      return { area: el.getBoundingClientRect().height, line: parseFloat(getComputedStyle(text).lineHeight), tallest: Math.max(0, ...rows.slice(1).map((y, i) => y - rows[i]!)) };
    });
    expect(area).toBeGreaterThanOrEqual(44);
    expect(tallest).toBeLessThanOrEqual(line + 1);
  }
});
