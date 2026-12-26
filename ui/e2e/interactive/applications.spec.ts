import { expect, test, type Page } from "@playwright/test";

import { fitsPhone } from "./helpers/access";
import { authenticate } from "../screenshots/helpers/auth";

// The list of applications, their parts and their releases (#3366, #3373,
// #3375), against the mock portal's "shop" and "intake".

const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/i;

async function open(page: Page, path: string) {
  await authenticate(page);
  await page.goto(`/portal/applications${path}`);
}

test("the list says what needs attention, and its address keeps the choice", async ({ page }) => {
  await open(page, "");
  await page.getByRole("button", { name: /^Needs attention \d+$/ }).click();
  await expect(page).toHaveURL(/f\.attention=yes/);
  await expect(page.getByRole("link", { name: "loyalty-cards" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("link", { name: "loyalty-cards" })).toBeVisible();
  await expect(page.getByRole("link", { name: "returns-desk" })).toHaveCount(0);
});

test("an address from before still opens what it named", async ({ page }) => {
  await open(page, "?show=attention");
  await expect(page).toHaveURL(/applications\?f\.attention=yes$/);
});

test("opens on its flow: an item says what it is linked to and opens its own flow", async ({ page }) => {
  await open(page, "/app-shop");
  await expect(page.getByRole("tab", { name: "Flow" })).toHaveAttribute("aria-selected", "true");
  await page.getByRole("button", { name: "Show it" }).click();
  const details = page.getByRole("complementary", { name: "Details" });
  await expect(details).toContainText("No source");
  await details.getByRole("button", { name: "Daily sales report" }).click();
  await expect(details.getByRole("region", { name: "Reads" })).toContainText("refunds");
  await details.getByRole("button", { name: "Open flow" }).click();
  await expect(page).toHaveURL(/\/automations\/script-001$/);
});

test("the flow is a list on a phone, and an older address of it still opens", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page, "/app-shop/diagram?version=14");
  const automations = page.getByRole("list", { name: "Automations" });
  await expect(automations).toContainText("Every day at 7:00 AM");
  await expect(page.getByRole("combobox", { name: "Version shown" })).toContainText("Release 14");
  await fitsPhone(page);
});

test("a part is named, never shown by its id, and removed only after a question", async ({ page }) => {
  await open(page, "/app-shop/parts");
  await expect(page.getByText("Daily sales report")).toBeVisible();
  await expect(page.getByText("Sales dashboard")).toBeVisible();
  expect(await page.getByRole("main").innerText()).not.toMatch(UUID);
  await page.getByRole("button", { name: "More actions for Order intake API" }).click();
  await page.getByRole("menuitem", { name: "Remove from the application…" }).click();
  const asked = page.getByRole("dialog");
  await expect(asked).toContainText("The automation is kept.");
  await asked.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("link", { name: "Order intake API" })).toBeVisible();
});

test("two parts are added by name, and one of another application cannot be", async ({ page }) => {
  await open(page, "/app-intake/parts");
  await page.getByRole("button", { name: "Add parts…" }).click();
  const box = page.getByRole("combobox", { name: /^Parts/ });
  await box.fill("shift");
  await expect(page.getByRole("option", { name: /Shift reminders/ })).toContainText("In the application shift-planner");
  await box.fill("plan deliveries");
  await page.getByRole("option", { name: /Plan deliveries/ }).click();
  await box.fill("count returned");
  await page.getByRole("option", { name: /Count returned items/ }).click();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Add 2 parts" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByText("Plan deliveries")).toBeVisible();
  await expect(page.getByText("Count returned items")).toBeVisible();
});

test("a release says what it will do, shows its steps, and what runs afterwards", async ({ page }) => {
  await open(page, "/app-shop");
  await page.getByRole("button", { name: "Release…" }).click();
  const window = page.getByRole("dialog");
  await expect(window).toContainText("It goes to dev. prod does not change");
  await expect(window.getByRole("list", { name: "Changes" })).toContainText("Migration 48");
  await window.getByRole("button", { name: "Release", exact: true }).click();
  await expect(window.getByText("Releasing 16 to dev")).toBeVisible();
  await expect(window.getByText("Release 16 runs in dev")).toBeVisible({ timeout: 20_000 });
});

test("a release goes on when its window is closed", async ({ page }) => {
  await open(page, "/app-shop");
  await page.getByRole("button", { name: "Release…" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Release", exact: true }).click();
  await expect(page.getByText("Releasing 16 to dev")).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "Close" }).first().click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByText("Release 16 runs in dev").first()).toBeVisible({ timeout: 40_000 });
});
