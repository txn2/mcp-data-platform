import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/pickers");
  await page.getByRole("heading", { name: "Pickers" }).waitFor();
});

const field = (page: Page, name: string) => page.locator('[data-slot="field"]').filter({ has: page.getByText(name, { exact: true }) });
const box = (page: Page, name: string) => page.getByRole("combobox", { name, exact: true });

/** Pastes into whatever has the cursor. */
const paste = (page: Page, text: string) =>
  page.evaluate((t) => {
    const data = new DataTransfer();
    data.setData("text", t);
    document.activeElement!.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
  }, text);

test("it opens on arrival with what was used recently, and any word finds it", async ({ page }) => {
  await page.getByRole("button", { name: "Remove Priya Shah" }).focus();
  await page.keyboard.press("Tab");
  const who = box(page, "Recipients");
  await expect(who).toBeFocused();
  await expect(who).toHaveAttribute("aria-expanded", "true");
  await expect(page.getByRole("group", { name: "Recently used" }).getByRole("option")).toHaveCount(3);

  await page.keyboard.type("an");
  await expect(page.getByRole("option").first()).toHaveText(/Analyst/);
  await expect(page.getByRole("option").first().locator("mark")).toHaveText("An");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("button", { name: "Remove Analyst" })).toBeVisible();
  await expect(who).toBeFocused();
  await expect(who).toHaveValue("");
  await expect(field(page, "Recipients")).toContainText("Tells 1 person, everyone with 2 personas and 1 channel.");
});

test("Enter in the list never sends the form, and Escape never chooses", async ({ page }) => {
  const who = box(page, "Recipients");
  await who.click();
  await page.keyboard.press("Enter");
  await page.keyboard.type("fina");
  await page.keyboard.press("Escape");
  await expect(who).toBeFocused();
  await expect(who).toHaveAttribute("aria-expanded", "false");
  await expect(who).toHaveValue("fina");
  await expect(who).toHaveAccessibleDescription(/“fina” is not in the list\. Select an item from the list or clear the field\./);
  await expect(field(page, "Recipients").getByRole("button", { name: "Remove Finance" })).toHaveCount(0);

  // What was typed and not chosen stops the form, so it is never lost unseen.
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Saved")).toHaveCount(0);
  await field(page, "Recipients").getByRole("button", { name: "Clear" }).click();
  await expect(who).toBeFocused();
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Saved")).toBeVisible();
});

test("leaving takes a whole address, marks it as new, and can be undone", async ({ page }) => {
  const who = box(page, "Recipients");
  await who.click();
  await page.keyboard.type("casey@supplier.example");
  await expect(page.getByRole("option", { name: /Add casey@supplier.example/ })).toBeVisible();
  // The first press works although leaving the field moves what is below it.
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Saved")).toBeVisible();
  await expect(field(page, "Recipients")).toContainText("Outside the portal");
  await field(page, "Recipients").getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("button", { name: "Remove casey@supplier.example" })).toHaveCount(0);
  await expect(who).toBeFocused();
});

test("a pasted list adds what it knows and says why the rest was left out", async ({ page }) => {
  await box(page, "Recipients").click();
  await paste(page, "Jordan Lee, Priya Shah\nLena Fisher; old-workspace\nops@");
  const f = field(page, "Recipients");
  await expect(f.getByText("1 was added, 1 was already added, 3 were not added").first()).toBeVisible();
  await expect(f.getByRole("listitem").filter({ hasText: "old-workspace" })).toContainText("Disconnected");
  await expect(f.getByRole("button", { name: "Close" })).toBeFocused();
  await f.getByRole("button", { name: "Add Lena Fischer instead" }).click();
  await expect(page.getByRole("button", { name: "Remove Lena Fischer" })).toBeVisible();
  await f.getByRole("button", { name: "Search" }).click();
  await expect(box(page, "Recipients")).toHaveValue("ops@");
  await expect(f.getByText("Enter a full email address, such as name@example.com.")).toBeVisible();
});

test("one that cannot be chosen says why, and a press does nothing", async ({ page }) => {
  const only = box(page, "Only for these connections");
  await only.click();
  const off = page.getByRole("option", { name: /old-warehouse/ });
  await expect(off).toHaveAttribute("aria-disabled", "true");
  await expect(off).toContainText("Turned off");
  await expect(page.getByRole("option", { name: /github/ })).toContainText("Someone has to sign in to it again on its page");
  await off.click({ force: true });
  await expect(page.getByRole("button", { name: "Remove old-warehouse" })).toHaveCount(0);
  await page.getByRole("option", { name: "warehouse Trino", exact: true }).click();
  await expect(page.getByRole("button", { name: "Remove warehouse" })).toBeVisible();
  // A second press takes it out, with the way back.
  await page.getByRole("option", { name: /^warehouse/ }).click();
  await expect(page.getByRole("button", { name: "Remove warehouse" })).toHaveCount(0);
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("button", { name: "Remove warehouse" })).toBeVisible();
});

test("removing keeps the cursor beside what was removed, and Backspace takes the last", async ({ page }) => {
  await field(page, "Recipients").getByRole("button", { name: "Remove Administrator" }).click();
  await expect(page.getByRole("button", { name: "Remove store-ops" })).toBeFocused();
  await box(page, "Recipients").click();
  await page.keyboard.press("Backspace");
  await expect(page.getByRole("button", { name: "Remove Priya Shah" })).toHaveCount(0);
  await expect(box(page, "Recipients")).toBeFocused();
});

test("one value: a press opens it, choosing closes it and keeps the cursor", async ({ page }) => {
  const owner = page.getByRole("button", { name: "Owner Jordan Lee" });
  await owner.click();
  await expect(box(page, "Owner")).toBeFocused();
  await expect(page.getByRole("option", { selected: true })).toHaveText(/Jordan Lee/);
  await page.keyboard.type("oritz");
  await expect(page.getByRole("group", { name: "Did you mean" })).toHaveCount(0);
  await box(page, "Owner").fill("sam");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("button", { name: "Owner Sam Ortiz" })).toBeFocused();
  await expect(page.getByRole("listbox")).toHaveCount(0);
});

test("a new tag is offered by its name, and the limit is said", async ({ page }) => {
  await box(page, "Tags").click();
  await page.keyboard.type("spring opening");
  await page.getByRole("option", { name: "Create tag “spring opening”" }).click();
  await expect(field(page, "Tags")).toContainText("spring opening· New");
  for (const t of ["stores", "returns", "campaign-0009"]) {
    await page.keyboard.type(t);
    await page.keyboard.press("Enter");
  }
  await expect(field(page, "Tags").getByRole("alert")).toHaveText("Up to 5 tags. Remove one to continue.");
  await expect(page.getByRole("button", { name: "Remove campaign-0009" })).toHaveCount(0);
});

test("the whole list: nothing is chosen until Done, and closing asks first", async ({ page }) => {
  await box(page, "Recipients").click();
  await page.getByRole("button", { name: /Browse all/ }).click();
  const all = page.getByRole("dialog", { name: "Recipients" });
  await all.getByRole("checkbox", { name: /Jordan Lee/ }).check();
  await expect(all.getByText("4 selected")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("alertdialog", { name: "Discard your selection?" })).toBeVisible();
  await page.getByRole("button", { name: "Keep selecting" }).click();
  await all.getByRole("searchbox").fill("finance");
  await all.getByRole("checkbox", { name: /^Finance/ }).check();
  await all.getByRole("button", { name: "Done" }).click();
  await expect(page.getByRole("button", { name: "Remove Jordan Lee" })).toBeVisible();
  await expect(box(page, "Recipients")).toBeFocused();
  await expect(page.getByRole("listbox")).toHaveCount(0);
});

test("a server's list: Enter waits for the answer, and a failure can be tried again", async ({ page }) => {
  const people = box(page, "People");
  await people.click();
  await expect(page.getByRole("option").first()).toBeVisible();
  await expect(page.getByRole("button", { name: "Browse all 1,200" })).toBeVisible();
  await page.keyboard.type("0777");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("button", { name: "Remove Store 0777" })).toBeVisible();
  await page.keyboard.type("fail");
  await expect(field(page, "People").getByRole("alert")).toContainText("The list could not be loaded.");
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
  await people.fill("");
  await paste(page, "Store 0003\nStore 0004\nNobody");
  await expect(page.getByText("2 were added, 1 was not added").first()).toBeVisible();
});

test("the list is never cut off, and follows its box", async ({ page }) => {
  const f = field(page, "Runs as");
  await f.getByRole("button", { name: /Runs as/ }).click();
  const list = page.locator('[data-slot="picker-list"]');
  const gap = async () => {
    const [a, b] = [(await list.boundingBox())!, (await f.locator('[data-slot="picker"]').boundingBox())!];
    return { inside: a.y >= 0 && a.y + a.height <= 900, beside: Math.min(Math.abs(a.y - (b.y + b.height)), Math.abs(a.y + a.height - b.y)) };
  };
  expect((await gap()).inside).toBe(true);
  expect((await gap()).beside).toBeLessThan(6);
  await page.mouse.wheel(0, -200);
  await expect.poll(async () => (await gap()).beside).toBeLessThan(6);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 800 } });

  test("it takes the whole screen, with the box at the top", async ({ page }) => {
    await page.getByRole("button", { name: "Owner Jordan Lee" }).click();
    const picker = field(page, "Owner").locator('[data-slot="picker"]');
    expect(await picker.boundingBox()).toEqual({ x: 0, y: 0, width: 390, height: 800 });
    await expect(box(page, "Owner")).toBeFocused();
    await page.getByRole("option", { name: /Sam Ortiz/ }).click();
    await expect(page.getByRole("button", { name: "Owner Sam Ortiz" })).toBeFocused();
    await page.getByRole("button", { name: "Owner Sam Ortiz" }).click();
    await page.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("button", { name: "Owner Sam Ortiz" })).toBeFocused();
  });
});
