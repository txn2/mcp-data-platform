import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/access-rules");
  await page.getByRole("heading", { name: "Access rules and patterns" }).waitFor();
});

const show = (page: Page, name: string) => page.locator("section").filter({ has: page.getByRole("heading", { name, exact: true }) }).last();
const tools = (page: Page) => show(page, "Tools a persona can use");
const box = (part: ReturnType<typeof show>) => part.getByRole("textbox", { name: "Add a rule" });
const line = (part: ReturnType<typeof show>, pattern: string) => part.getByRole("list", { name: "Rules" }).getByRole("listitem").filter({ hasText: pattern });
const item = (part: ReturnType<typeof show>, name: string) => part.getByRole("radiogroup", { name: `Rule for ${name}`, exact: true });
const undo = (page: Page) => page.getByRole("button", { name: "Undo" });

test("a pattern says what it matches and opens while it is typed, before it is added", async ({ page }) => {
  const part = tools(page);
  await expect(part).toContainText("This persona can use 6 of 17 tools.");
  await box(part).fill("manage_*");
  await expect(part).toContainText("Matches 4 tools: manage_script, manage_asset, manage_project, manage_site.");
  await expect(part).toContainText("Opens all of them.");
  await expect(part).toContainText("This persona can use 6 of 17 tools.");

  await part.getByRole("radiogroup", { name: "What the rule does" }).getByText("Deny").click();
  await expect(part).toContainText("Changes nothing now: none of them was open.");
  await box(part).fill("trino_q*");
  await expect(part).toContainText("Closes 1: trino_query.");

  await part.getByRole("radiogroup", { name: "What the rule does" }).getByText("Allow").click();
  await box(part).fill("manage_*");
  await box(part).press("Enter");
  await expect(part).toContainText("This persona can use 10 of 17 tools.");
  await expect(box(part)).toBeFocused();
  await expect(box(part)).toHaveValue("");
  await part.getByRole("button", { name: "See what changes (4)" }).click();
  await expect(part.getByRole("group", { name: "What changes" })).toHaveText("Opened (4) manage_script, manage_asset, manage_project, manage_site");
});

test("a pattern that matches nothing, everything or is not one says so", async ({ page }) => {
  const part = tools(page);
  await box(part).fill("zz_*");
  await expect(part).toContainText("Matches no tool today. It will apply when one with such a name is added.");
  await box(part).fill("*");
  await expect(part).toContainText("Matches every tool");
  await box(part).fill("trino_* s3_*");
  await expect(part).toContainText("A name has no spaces or commas. Add one pattern at a time, such as trino_*.");
  await expect(box(part)).toHaveAttribute("aria-invalid", "true");
  await expect(part.getByRole("button", { name: "Add", exact: true })).toBeDisabled();
  await box(part).fill("search");
  await expect(part).toContainText("This rule is already in the list.");
  await expect(line(show(page, "Rules that do nothing, and the longest names"), "vendor_something")).toContainText("Matches no tool today");
});

test("looking one up says which rule decided", async ({ page }) => {
  const part = tools(page);
  await part.getByRole("searchbox", { name: "Look up a tool" }).fill("change data");
  await expect(part.getByRole("list", { name: "Every tool" }).getByRole("listitem")).toHaveCount(1);
  await expect(part.getByRole("list", { name: "Every tool" })).toContainText("Cannot use. Denied by trino_ex*");
  await part.getByRole("searchbox", { name: "Look up a tool" }).fill("nothing like it");
  await expect(part).toContainText("No tool matches “nothing like it”.");
});

test("allowing what a rule denies asks first, names the rule and what else would open", async ({ page }) => {
  const part = tools(page);
  await item(part, "trino_execute").getByText("Allow").click();
  const asks = page.getByRole("dialog");
  await expect(asks).toContainText("Allow “trino_execute”?");
  await expect(asks).toContainText("The rule trino_ex* denies it, and a rule that denies always wins. To allow it, that rule has to go.");
  await expect(asks).toContainText("Without the rule, one more is open too: trino_export.");
  await expect(asks.getByRole("button", { name: "Cancel" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(line(part, "trino_ex*")).toHaveCount(1);

  await item(part, "trino_execute").getByText("Allow").click();
  await asks.getByRole("button", { name: "Remove the rule" }).click();
  await expect(part).toContainText("This persona can use 8 of 17 tools.");
  await expect(page.getByText("Removed the rule trino_ex*")).toBeVisible();
  await undo(page).click();
  await expect(part).toContainText("This persona can use 6 of 17 tools.");
});

test("removing a rule moves the cursor to the next one, and can be undone in its place", async ({ page }) => {
  const part = tools(page);
  await part.getByRole("button", { name: "Remove Allow fetch" }).click();
  await expect(part.getByRole("button", { name: "Remove Allow trino_*" })).toBeFocused();
  await undo(page).click();
  await expect(part.getByRole("list", { name: "Rules" }).locator("code")).toHaveText(["search", "fetch", "trino_*", "trino_ex*", "save_asset"]);

  const one = show(page, "One rule");
  await one.getByRole("button", { name: "Remove Allow fetch" }).click();
  await expect(box(one)).toBeFocused();
  await expect(one).toContainText("No rules yet. Nothing is open.");
});

test("a ready-made list says what it opens, closes and replaces", async ({ page }) => {
  const part = tools(page);
  await part.getByRole("button", { name: "Start from a ready-made set" }).click();
  await page.getByRole("menuitem", { name: /^Reading only/ }).click();
  const asks = page.getByRole("dialog");
  await expect(asks).toContainText("It replaces the 5 rules you have now.");
  await expect(asks).toContainText("Opens 4: s3_list, api_discover, list_connections, platform_info");
  await expect(asks).toContainText("Closes 1: save_asset");
  await expect(asks).toContainText("Nothing applies until you save.");
  await asks.getByRole("button", { name: "Use these rules" }).click();
  await expect(part).toContainText("This persona can use 9 of 17 tools.");
  await expect(part.getByRole("button", { name: "Show all 9" })).toBeVisible();
});

test("a rule that is only typed holds up the save, and Enter in the search does not save", async ({ page }) => {
  const part = tools(page);
  await box(part).fill("manage_*");
  await expect(part).toContainText("The box holds a rule that is not added yet");
  await part.getByRole("button", { name: "Save", exact: true }).click();
  await expect(part.getByRole("alert")).toHaveText("This is not added yet. Add it, or empty the box.");
  await expect(box(part)).toBeFocused();
  await box(part).press("Enter");
  await part.getByRole("searchbox", { name: "Look up a tool" }).press("Enter");
  await expect(part.getByRole("button", { name: /^See what changes/ })).toBeVisible();
  await part.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Rules saved")).toBeVisible();
  await expect(part).toContainText("All changes saved");
  await expect(part.getByRole("button", { name: "Save", exact: true })).toBeFocused();
});

test("a save that fails keeps the changes, and discarding them can be undone", async ({ page }) => {
  const part = show(page, "Saving fails");
  await part.getByRole("button", { name: "Remove Allow search" }).click();
  await part.getByRole("button", { name: "Save", exact: true }).click();
  await expect(part.getByRole("alert")).toContainText("The rules were not saved: the connection dropped. Your changes are still here, and the saved rules still apply. Try again.");
  await part.getByRole("button", { name: "Discard changes" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Discard changes" }).click();
  await expect(line(part, "search")).toHaveCount(1);
  await expect(part.getByRole("button", { name: "Discard changes" })).toBeFocused();
  await undo(page).click();
  await expect(line(part, "search")).toHaveCount(0);
});

test("tables are left out by the start of their name, and wildcards are refused", async ({ page }) => {
  const part = show(page, "Tables a scan leaves out");
  await expect(part).toContainText("The scan reads 4 of 8 tables.");
  await box(part).fill("*.tmp_*");
  await expect(part).toContainText("Wildcards (*) are not supported here.");
  await box(part).fill("main.finance.budget_2026");
  await expect(part).toContainText("Changes nothing now: none of them was read.");
  await item(part, "main.finance.budget_2026").getByText("Read").click();
  await expect(page.getByRole("dialog")).toContainText("The rule main.finance leaves it out. To read it, that rule has to go.");
});

test("whoever may only look has nothing to change", async ({ page }) => {
  for (const name of ["Read only", "A persona for people outside the company"]) {
    const part = show(page, name);
    await expect(part.getByRole("button", { name: /Remove|Save|Start from/ })).toHaveCount(0);
    await expect(part.getByRole("radiogroup", { name: /^Rule for/ })).toHaveCount(0);
  }
  await expect(show(page, "A persona for people outside the company")).toContainText("This persona can use no tools.");
});

test("more tools are added where the reader is", async ({ page }) => {
  const part = show(page, "Many rules and many tools");
  await part.getByRole("button", { name: "Show 60 more of 357" }).click();
  await expect(part.locator("[data-item]").nth(40)).toBeFocused();
  await expect(part.getByRole("button", { name: "Show 60 more of 297" })).toBeVisible();
});

test("an address can be tried", async ({ page }) => {
  const part = show(page, "Refused addresses");
  const address = part.getByRole("textbox", { name: "Address to try" });
  const answers: [string, string][] = [
    ["10.2.3.4", "Refused. Private networks, always refused."],
    ["::ffff:203.0.113.9", "Refused. It is in 203.0.113.0/24, added for this portal."],
    ["198.51.100.200", "Not refused."],
    ["files.example.com", "This is a name."],
    ["203.0.", "This is not a whole address yet."],
  ];
  for (const [typed, says] of answers) {
    await address.fill(typed);
    await expect(part.getByRole("status")).toContainText(says);
  }
});
