import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/settings-page");
  await page.getByRole("heading", { name: "Settings pages" }).waitFor();
});

const specimen = (page: Page, name: string) => page.locator(`[data-specimen="${name}"]`);
const all = (page: Page) => specimen(page, "All settings");
const nav = (page: Page) => all(page).getByRole("navigation", { name: "Settings" });
const field = (page: Page, name: string) => all(page).getByRole("textbox", { name });
const bar = (page: Page) => all(page).locator("[data-slot=save-bar]");
const shot = async (page: Page, name: string) => {
  if (process.env.GALLERY_SHOTS) await page.screenshot({ path: `${process.env.GALLERY_SHOTS}/${name}.png` });
};

test("a setting is found by another word for it, and opened with the cursor in it", async ({ page }) => {
  await nav(page).getByRole("searchbox").fill("smtp");
  await expect(nav(page).getByRole("status")).toHaveText("1 setting found");
  await page.keyboard.press("Enter");
  await expect(field(page, "Server")).toBeFocused();
  await nav(page).getByRole("searchbox").fill("largest");
  await shot(page, "find-1440");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(all(page).getByRole("heading", { name: "Sites" })).toBeVisible();
  await expect(field(page, "Largest file")).toBeFocused();
});

test("nothing found says so, and leads back to all of them", async ({ page }) => {
  await nav(page).getByRole("searchbox").fill("zebra");
  await expect(nav(page).getByRole("status")).toHaveText("Nothing is called “zebra”.");
  await nav(page).getByRole("button", { name: "Show all" }).click();
  await expect(nav(page).getByRole("link", { name: "Approvals" })).toBeVisible();
});

test("one button saves the section, and says what changed and what was saved", async ({ page }) => {
  await expect(bar(page).getByRole("button", { name: "Save" })).toHaveAttribute("aria-disabled", "true");
  await field(page, "Port").fill("2525");
  await field(page, "Sender name").fill("Store reports");
  await expect(bar(page).getByRole("status")).toHaveText("Changed: Port, Sender name");
  await expect(nav(page).getByRole("link", { name: /Email/ })).toContainText("not saved");
  await page.keyboard.press("ControlOrMeta+s");
  await expect(bar(page).getByRole("status")).toHaveText("Saved: Port, Sender name");
  await expect(nav(page).getByRole("link", { name: /Email/ })).not.toContainText("not saved");
});

test("a mistake stops the save and takes the cursor", async ({ page }) => {
  await field(page, "Port").fill("99999");
  await bar(page).getByRole("button", { name: "Save" }).click();
  await expect(field(page, "Port")).toBeFocused();
  await expect(bar(page).getByRole("status")).toHaveText("Changed: Port");
});

test("the usual value is one press away", async ({ page }) => {
  const changed = specimen(page, "Changed, not saved");
  await changed.getByRole("button", { name: "Use that for Port" }).click();
  await expect(changed.getByRole("textbox", { name: "Port" })).toHaveValue("587");
  await expect(changed.getByRole("textbox", { name: "Port" })).toBeFocused();
});

test("leaving with changes lists them, and saves them, drops them or stays", async ({ page }) => {
  await field(page, "Port").fill("2525");
  await nav(page).getByRole("link", { name: "Approvals" }).click();
  const question = page.getByRole("dialog", { name: "Save your changes to Email?" });
  await expect(question).toContainText("587");
  await expect(question).toContainText("2525");
  await shot(page, "leave-1440");
  await question.getByRole("button", { name: "Keep editing" }).click();
  await expect(field(page, "Port")).toHaveValue("2,525");
  await nav(page).getByRole("link", { name: "Approvals" }).click();
  await question.getByRole("button", { name: "Save and go on" }).click();
  await expect(all(page).getByRole("heading", { name: "Approvals" })).toBeFocused();
  await expect(page.getByText("Email saved")).toBeVisible();
  await field(page, "Largest file").fill("80");
  await nav(page).getByRole("link", { name: "Webhooks" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Leave without saving" }).click();
  await expect(all(page).getByRole("heading", { name: "Webhooks" })).toBeFocused();
});

test("leaving with a mistake stays, with the cursor on it", async ({ page }) => {
  await field(page, "Server").fill("");
  await nav(page).getByRole("link", { name: "Approvals" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Save and go on" }).click();
  await expect(field(page, "Server")).toBeFocused();
  await expect(all(page).getByRole("heading", { name: "Email" })).toBeVisible();
});

test("a section chosen while another is being saved opens after it", async ({ page }) => {
  await field(page, "Port").fill("2525");
  await bar(page).getByRole("button", { name: "Save" }).click();
  await nav(page).getByRole("link", { name: "Approvals" }).click();
  await expect(page.getByText("Saving first. Approvals opens after that.")).toBeVisible();
  await expect(all(page).getByRole("heading", { name: "Approvals" })).toBeVisible();
});

test("two changes that affect many people make one question", async ({ page }) => {
  const risky = specimen(page, "Changes that affect many people");
  await risky.getByRole("button", { name: "Save" }).click();
  const question = page.getByRole("dialog", { name: "Save all of these changes?" });
  await expect(question).toContainText("Turn off email");
  await expect(question).toContainText("Send the password without protection");
  await shot(page, "risk-1440");
  await question.getByRole("button", { name: "Save them all" }).click();
  await expect(risky.locator("[data-slot=save-bar]").getByRole("status")).toHaveText("Saved: Send email, Connection");
});

test("a failed save keeps everything and says why", async ({ page }) => {
  const fails = specimen(page, "A save that fails");
  await fails.getByRole("button", { name: "Save" }).click();
  await expect(fails.getByRole("alert")).toContainText("It was not saved: the connection dropped.");
  await expect(fails.getByRole("button", { name: "Try again" })).toBeFocused();
  await expect(fails.getByRole("textbox", { name: "Sender name" })).toHaveValue("Store reports");
});

test("discarding lists what is dropped, and can be undone", async ({ page }) => {
  const changed = specimen(page, "Changed, not saved");
  await changed.getByRole("button", { name: "Discard changes" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Discard changes" }).click();
  await expect(changed.getByRole("textbox", { name: "Sender name" })).toHaveValue("Data platform");
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(changed.getByRole("textbox", { name: "Sender name" })).toHaveValue("Store reports");
});

test("values that cannot be changed are text, with who can change them", async ({ page }) => {
  const file = specimen(page, "Something is wrong, and some values come from the configuration file");
  await expect(file.getByRole("textbox", { name: "Server" })).toHaveCount(0);
  await expect(file.locator("[data-setting=host]")).toContainText("Only someone who installs this platform can change it.");
  const look = specimen(page, "Only to look at");
  await expect(look.getByRole("textbox")).toHaveCount(0);
  await expect(look.getByRole("button", { name: "Save" })).toHaveCount(0);
});

test("on a phone the list opens over the section, and what was typed stays", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(nav(page)).toHaveCount(0);
  await field(page, "Port").fill("2525");
  await all(page).getByRole("button", { name: "All settings" }).click();
  await expect(nav(page).getByRole("searchbox")).toBeFocused();
  await shot(page, "list-390");
  await page.keyboard.press("Escape");
  await expect(all(page).getByRole("button", { name: "All settings" })).toBeFocused();
  await expect(field(page, "Port")).toHaveValue("2,525");
});
