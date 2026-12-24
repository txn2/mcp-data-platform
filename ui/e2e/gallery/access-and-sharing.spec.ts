import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/access-and-sharing");
  await page.getByRole("heading", { name: "Access and sharing" }).waitFor();
});

const section = (page: Page, name: string, at = 0) => page.getByRole("region", { name, exact: true }).nth(at);
const team = (page: Page) => section(page, "Team");
const row = (page: Page, name: string) => team(page).getByRole("listitem").filter({ hasText: name });

test("the answer comes first, and counts who is let in from somewhere else", async ({ page }) => {
  await expect(team(page)).toContainText(/5 people and everyone with the persona .?Store manager.? and .?Analyst.? can open this project\. 4 people can change it\./);
  await expect(row(page, "Alex Rivera")).toContainText("Lead, through the project Retail");
  await expect(row(page, "Alex Rivera").getByRole("button")).toHaveCount(0);
  await expect(row(page, "Alex Rivera").getByRole("link")).toHaveAccessibleName("Change it there, in Retail");
});

test("the last lead cannot be removed or changed, and it says what to do first", async ({ page }) => {
  await row(page, "You").getByRole("button", { name: "Leave" }).click();
  const asks = page.getByRole("dialog");
  await expect(asks).toContainText("You are the only person added here as a lead");
  await expect(asks).toContainText("Make someone else a lead first.");
  await expect(asks.getByRole("button")).toHaveText(["OK"]);
  await page.keyboard.press("Escape");
  await expect(row(page, "You").getByRole("button", { name: "Leave" })).toBeFocused();

  await row(page, "You").getByRole("button", { name: "Your role: Lead" }).click();
  const viewer = page.getByRole("menuitemradio", { name: /^Viewer/ });
  await expect(viewer).toContainText("Make someone else a lead first");
  await viewer.click({ force: true });
  await page.keyboard.press("Escape");
  await expect(row(page, "You").getByRole("button", { name: "Your role: Lead" })).toBeVisible();
});

test("removing someone says what they lose, and can be undone", async ({ page }) => {
  await row(page, "Jordan Lee").getByRole("button", { name: "Remove Jordan Lee" }).click();
  const asks = page.getByRole("dialog");
  await expect(asks).toContainText("They can no longer open this project");
  await expect(asks.getByRole("button", { name: "Cancel" })).toBeFocused();
  await asks.getByRole("button", { name: "Remove" }).click();
  await expect(asks).toBeHidden();
  await expect(row(page, "Jordan Lee")).toHaveCount(0);
  await expect(row(page, "Lena Fischer").getByRole("button").first()).toBeFocused();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(row(page, "Jordan Lee")).toBeVisible();
});

test("a role changes where it stands, and the cursor comes back to it", async ({ page }) => {
  await row(page, "Lena Fischer").getByRole("button", { name: "Role of Lena Fischer: Member" }).press("Enter");
  await page.getByRole("menuitemradio", { name: /^Lead/ }).press("Enter");
  await expect(row(page, "Lena Fischer").getByRole("button", { name: "Role of Lena Fischer: Lead" })).toBeFocused();
  await expect(page.getByRole("status").filter({ hasText: "Lena Fischer: Lead" })).toBeVisible();
  // With a second lead the first may go.
  await row(page, "You").getByRole("button", { name: "Leave" }).click();
  await expect(page.getByRole("dialog")).toContainText("Leave this project?");
});

test("several are added at once, with the role that may do least chosen to start with", async ({ page }) => {
  await team(page).getByRole("button", { name: "Add people" }).click();
  const who = team(page).getByRole("combobox", { name: "Who" });
  await expect(who).toBeFocused();
  await who.click();
  await page.getByRole("option", { name: /Sam Ortiz/ }).click();
  await expect(page.getByRole("option", { name: /Jordan Lee/ })).toHaveAttribute("aria-disabled", "true");
  await page.keyboard.type("engineer");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Escape");
  await expect(team(page).getByRole("radio", { name: /Viewer/ })).toBeChecked();
  await team(page).getByRole("button", { name: "Add 2 as Viewer" }).click();
  await expect(page.getByRole("status").filter({ hasText: "2 added" })).toBeVisible();
  await expect(team(page).getByRole("button", { name: "Add people" })).toBeFocused();
  await expect(row(page, "Sam Ortiz")).toContainText("Viewer");
});

test("what cannot be saved says who still has access, and keeps the choice", async ({ page }) => {
  const failing = section(page, "Team, when saving fails");
  await failing.getByRole("button", { name: "Role of Jordan Lee: Member" }).click();
  await page.getByRole("menuitemradio", { name: /^Viewer/ }).click();
  await expect(failing.getByRole("alert")).toHaveText(/Not changed: Jordan Lee is still Member\. The connection dropped\./);
  await failing.getByRole("button", { name: "Add people" }).click();
  await failing.getByRole("combobox", { name: "Who" }).fill("sam");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Escape");
  await failing.getByRole("button", { name: "Add as Viewer" }).click();
  await expect(failing.getByRole("alert")).toContainText("No one was added.");
  await expect(failing.getByRole("button", { name: "Remove Sam Ortiz" })).toBeVisible();
});

test("a site is made public only in a step of its own, which says what everyone will see", async ({ page }) => {
  const site = section(page, "Who can open the site");
  await site.getByRole("button", { name: "Change who can open the public site" }).click();
  await site.getByRole("radio", { name: /Anyone on the internet/ }).check();
  await expect(site).toContainText("phone numbers of 41 store managers");
  await site.getByRole("button", { name: "Make it public…" }).click();
  // Nothing has changed yet. The page behind a question is out of reach of roles.
  await expect(page.locator('[data-place="live"]').first()).toContainText("Public site: anyone with an account here");
  const asks = page.getByRole("dialog");
  await expect(asks).toContainText("Make store-finder.example.com public?");
  await asks.getByRole("button", { name: "Make it public" }).click();
  await expect(site).toContainText("Public site: anyone on the internet");
  await expect(site.getByRole("button", { name: "Change who can open the public site" })).toBeFocused();
});

test("a request is answered where it stands, and the cursor goes to the next", async ({ page }) => {
  const card = page.getByRole("listitem").filter({ hasText: "Sam Ortiz asks to open" }).first();
  await card.getByRole("button", { name: "Decline…" }).click();
  await expect(card.getByRole("textbox", { name: "Tell them why" })).toBeFocused();
  await page.keyboard.type("Ask Lena");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toContainText("Discard your changes?");
  await page.getByRole("button", { name: "Keep writing" }).click();
  await card.getByRole("button", { name: "Decline", exact: true }).click();
  await expect(page.getByText("Declined. Sam Ortiz was told")).toBeVisible();
  const next = page.getByRole("listitem").filter({ hasText: "Zoë Ångström-Núñez asks to open" });
  await expect(next.getByRole("button", { name: "Let them open it" })).toBeFocused();
});

test("a guest can only be let in to look", async ({ page }) => {
  const guest = page.getByRole("listitem").filter({ hasText: "dana@partner.example asks to open" });
  await expect(guest.getByRole("button")).toHaveText([/ago|yesterday/, "Let them open it", "Decline…"]);
});

test("two reasons are both named, and it says that taking one away is not enough", async ({ page }) => {
  const answer = page.getByRole("status").filter({ hasText: "Yes. Jordan Lee can open" });
  await expect(answer.getByRole("listitem")).toHaveCount(2);
  await expect(answer).toContainText("Taking one of these away is not enough.");
  await expect(page.getByRole("status").filter({ hasText: "No. Jordan Lee cannot open" })).toContainText("Nobody shared it with them");
});

test("a long list is searched and opened in full", async ({ page }) => {
  const long = section(page, "A large team");
  await expect(long.getByRole("listitem")).toHaveCount(20);
  await long.getByRole("button", { name: "Show all 230" }).click();
  await expect(long.getByRole("listitem")).toHaveCount(230);
  await long.getByRole("searchbox").fill("nobody at all");
  await expect(long).toContainText("Nobody here is called “nobody at all”.");
});
