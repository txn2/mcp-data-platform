import { expect, test } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/fields");
  await page.getByRole("heading", { name: "Form fields" }).waitFor();
});

test("a form with mistakes is not sent, lists them and goes to the first", async ({ page }) => {
  const form = page.getByRole("form", { name: "New endpoint" });
  await form.getByRole("button", { name: "Save" }).click();
  await expect(form.getByText("2 fields need a change")).toBeVisible();
  await expect(form.getByLabel("Name")).toBeFocused();
  await expect(form.getByText("Type a name, such as Weekly sales.")).toBeVisible();
  await form.getByRole("button", { name: "Contact" }).click();
  await expect(form.getByLabel("Contact")).toBeFocused();

  await form.getByLabel("Name").fill("Weekly sales");
  await form.getByLabel("Contact").fill("Dana Lee <dana@example.com>");
  await form.getByRole("button", { name: "Save" }).click();
  await expect(form.getByLabel("Contact")).toHaveValue("dana@example.com");
  await expect(form.getByRole("status")).toHaveText("Saved");
});

test("an error waits until the field is left, then follows the typing", async ({ page }) => {
  const contact = page.getByRole("form", { name: "New endpoint" }).getByLabel("Contact");
  await contact.pressSequentially("dana@");
  await expect(contact).not.toHaveAttribute("aria-invalid", "true");
  await contact.blur();
  await expect(contact).toHaveAttribute("aria-invalid", "true");
  await expect(contact).toHaveAccessibleDescription(/is not a whole address/);
  await contact.fill("dana@example.com");
  await expect(contact).not.toHaveAttribute("aria-invalid", "true");
});

test("a limit is counted near the end and the error says how much to take out", async ({ page }) => {
  const title = page.getByLabel("Title", { exact: true });
  await expect(title).toHaveAccessibleDescription(/Up to 80 characters/);
  await title.fill("x".repeat(70));
  await expect(title).toHaveAccessibleDescription(/70 of 80/);
  await title.fill("x".repeat(83));
  await title.blur();
  await expect(title).toHaveAccessibleDescription(/Take out 3\./);
});

test("a pasted length of time finds its unit, and one out of range is refused", async ({ page }) => {
  const keep = page.getByRole("textbox", { name: "Keep for" });
  await keep.fill("72h");
  await keep.blur();
  await expect(keep).toHaveValue("3");
  await expect(page.getByRole("combobox", { name: "Keep for, unit" })).toHaveText("days");
  await keep.fill("400");
  await keep.blur();
  await expect(keep).toHaveAccessibleDescription(/can be from 1 hour to 90 days\. 400 days is too long\./);
});

test("a comma on its way to a decimal is not rewritten while typing", async ({ page }) => {
  const size = page.getByRole("textbox", { name: "Largest file" });
  await size.fill("");
  await size.pressSequentially("1,5");
  await expect(size).toHaveValue("1,5");
});

test("a switch works by keyboard and says what it is doing", async ({ page }) => {
  const take = page.getByRole("switch", { name: "Take requests" });
  await take.focus();
  await page.keyboard.press("Space");
  await expect(take).toHaveAttribute("aria-checked", "true");
  await expect(take).toContainText("Turning on…");
  await expect(take).toContainText(/^On$/);
});

test("radio choices move with the arrows", async ({ page }) => {
  const group = page.getByRole("radiogroup", { name: "Who can open it" });
  await group.getByRole("radio", { name: /team/ }).focus();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await expect(group.getByRole("radio", { name: "Only the people you name" })).toBeChecked();
  await expect(group.getByText("A picker for people goes here.")).toBeVisible();
});

test("a time names its zone, and one the clocks skip is refused", async ({ page }) => {
  await expect(page.getByLabel("Starts")).toHaveAccessibleDescription(/Wednesday, July 1, 2026 at 9:00 AM in Kolkata/);
  const night = page.getByLabel("On a night the clocks change");
  await night.focus();
  await night.blur();
  await expect(night).toHaveAccessibleDescription(/this time does not exist in Chicago/);
});

test("a stored secret can be replaced, and kept after all", async ({ page }) => {
  const secrets = page.locator('[data-specimen="Secrets"]');
  await secrets.getByRole("button", { name: "Replace" }).click();
  const password = secrets.getByRole("textbox", { name: "Password" }).or(secrets.getByLabel("Password", { exact: true }));
  await expect(password).toBeFocused();
  await page.keyboard.type("short");
  await password.blur();
  await expect(password).toHaveAccessibleDescription(/at least 8 characters/);
  await secrets.getByRole("button", { name: "Keep the stored one" }).click();
  await expect(secrets.getByText("Set by Priya Shah on December 3")).toBeVisible();
});
