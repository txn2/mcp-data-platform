import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ page }) => {
  await page.goto("/portal/gallery/share");
  await page.getByRole("heading", { name: "Share", exact: true }).waitFor();
});

const box = (page: Page) => page.getByRole("combobox", { name: "People, personas or an email address" });
const rows = (page: Page) => page.getByTestId("access-row");
const said = (page: Page) => page.locator("[data-slot=toast]");
const ask = (page: Page, name: string) => page.getByRole("dialog", { name });

async function open(page: Page, item: string) {
  await page.getByRole("button", { name: item, exact: true }).click();
  const dialog = page.getByRole("dialog", { name: /^Share “/, includeHidden: true });
  await expect(dialog).toBeVisible();
  return dialog;
}

/** Types what names someone, waits for the answer, and takes the first. */
async function add(page: Page, text: string, option: RegExp) {
  await box(page).fill(text);
  await page.getByRole("option", { name: option }).click();
}

test("nothing opens to anyone until that is agreed to", async ({ page }) => {
  const sent: string[] = [];
  await page.exposeFunction("noteSent", (what: string) => sent.push(what));
  await page.evaluate(() => {
    const real = window.fetch;
    window.fetch = (input, init) => {
      if (init?.method && init.method !== "GET") void (window as unknown as { noteSent: (w: string) => void }).noteSent(`${init.method} ${String(init.body)}`);
      return real(input, init);
    };
  });
  const dialog = await open(page, "Nobody yet");
  const menu = dialog.getByRole("button", { name: /^General access:/ });
  await menu.click();
  await page.getByRole("menuitemradio", { name: /Anyone with the link/ }).click();
  const question = ask(page, "Let anyone with the link open this?");
  await expect(question).toContainText("without signing in, and can forward it");
  await question.getByRole("button", { name: "Cancel" }).click();
  await expect(menu).toHaveAccessibleName("General access: Only people added");
  expect(sent).toEqual([]);

  await menu.click();
  await page.getByRole("menuitemradio", { name: /Anyone with the link/ }).click();
  await question.getByRole("button", { name: "Turn on" }).click();
  await expect(menu).toHaveAccessibleName("General access: Anyone with the link");
  await expect(dialog.getByTestId("link-settings")).toContainText("Link stops working");
  await expect(dialog.getByTestId("share-footer")).toContainText("Anyone who gets this link can open it, without signing in.");
  expect(sent).toHaveLength(1);
});

test("someone removed can be put back, and the cursor is not lost", async ({ page }) => {
  await open(page, "People, a persona and a guest");
  await page.getByRole("button", { name: "What Marcus Webb can do: Can edit" }).click();
  await page.getByRole("menuitem", { name: "Remove access" }).click();
  await expect(said(page)).toContainText("Removed Marcus Webb");
  await expect(rows(page).filter({ hasText: "Marcus Webb" })).toHaveCount(0);
  expect(await page.evaluate(() => document.activeElement?.closest("[role=dialog]") !== null)).toBe(true);
  await said(page).getByRole("button", { name: "Undo" }).click();
  await expect(page.getByRole("button", { name: "What Marcus Webb can do: Can edit" })).toBeVisible();
});

test("a guest can only view, and it says why", async ({ page }) => {
  await open(page, "People, a persona and a guest");
  await page.getByRole("button", { name: "What dana@partner.example can do: Can view" }).click();
  const edit = page.getByRole("menuitemradio", { name: /Can edit/ });
  await expect(edit).toHaveAttribute("aria-disabled", "true");
  await expect(edit).toContainText("Needs an account first.");
});

test("one that is refused stays with the reason, and the others have access", async ({ page }) => {
  const dialog = await open(page, "A link that has ended");
  await add(page, "marcus", /Marcus Webb/);
  await expect(box(page)).toBeFocused();
  await add(page, "refused", /Rae Fused/);
  await box(page).press("Escape");
  await dialog.getByRole("button", { name: "Share with 2" }).click();
  await expect(dialog.getByTestId("share-refusal")).toContainText("Rae Fused was not added. That account is closed.");
  await expect(dialog.locator("[data-slot=picker-chip]")).toHaveText(/Rae Fused/);
  await expect(dialog.getByRole("button", { name: "Try again" })).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(rows(page).filter({ hasText: "Marcus Webb" })).toHaveCount(1);
  await expect(rows(page).filter({ hasText: "Rae Fused" })).toHaveCount(0);
});

test("two people chosen are not lost without a question", async ({ page }) => {
  const dialog = await open(page, "Nobody yet");
  await add(page, "sam", /Sam Ortiz/);
  await add(page, "alex", /Alex Rivera/);
  await box(page).press("Escape");
  await page.keyboard.press("Escape");
  const question = page.getByRole("alertdialog", { name: "Leave without sharing?" });
  await question.getByRole("button", { name: "Stay here" }).click();
  await expect(dialog.locator("[data-slot=picker-chip]")).toHaveCount(2);
});

test("someone who has access is not added twice", async ({ page }) => {
  await open(page, "People, a persona and a guest");
  await box(page).fill("marcus");
  await expect(page.getByRole("option", { name: /Marcus Webb/ })).toHaveAttribute("aria-disabled", "true");
  await expect(page.getByRole("option", { name: /Marcus Webb/ })).toContainText("Can edit already");
});

test("an editor adds viewers and decides nothing else", async ({ page }) => {
  const dialog = await open(page, "An editor, who can add viewers");
  await expect(dialog.getByRole("button", { name: /^General access:/ })).toHaveCount(0);
  await expect(dialog.getByRole("button", { name: "Post to a channel" })).toHaveCount(0);
  await expect(dialog.getByRole("button", { name: /What Marcus Webb can do/ })).toHaveCount(0);
  await dialog.getByRole("button", { name: /What Lena Fischer can do/ }).click();
  await expect(page.getByRole("menuitemradio")).toHaveCount(1);
  await expect(page.getByRole("menuitem", { name: "Remove access" })).toBeVisible();
});

test("someone who cannot share is told who can, and sees no names", async ({ page }) => {
  const dialog = await open(page, "Someone who cannot share it");
  await expect(dialog).toContainText("Only the owner, Marcus Webb, can add people.");
  await expect(box(page)).toHaveCount(0);
  await expect(rows(page)).toHaveCount(0);
});

test("a link that lets more people in than General access says is pointed out, and no link is written out", async ({ page }) => {
  const dialog = await open(page, "Posts and an older link");
  await expect(dialog).toContainText("2 other links let anyone in without signing in.");
  await dialog.getByRole("button", { name: "Show", exact: true }).click();
  await expect(dialog.getByRole("button", { name: /More sharing settings/ })).toBeFocused();
  await expect(dialog.getByTestId("posted-row")).toHaveCount(2);
  await expect(dialog.getByTestId("other-link")).toHaveCount(1);
  expect(await dialog.evaluate((el) => el.outerHTML)).not.toContain("gallery-");
});

test("a list that did not load says that nothing changed", async ({ page }) => {
  const dialog = await open(page, "Not loaded");
  await expect(dialog).toContainText("Nobody’s access has changed.");
  await expect(dialog.getByRole("button", { name: "Try again" })).toBeVisible();
  await expect(dialog.getByTestId("general-sentence")).toHaveCount(0);
});

for (const [item, width, scheme] of [["43 people and personas", 390, "light"], ["Posts and an older link", 390, "dark"], ["Anyone with the link", 1440, "light"], ["Someone is asking", 1440, "dark"]] as const) {
  test(`${item} at ${width}, ${scheme}: it fits, reads and can be pressed`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.setViewportSize({ width, height: 844 });
    const dialog = await open(page, item);
    await expect(rows(page).first()).toBeVisible();
    const more = dialog.getByRole("button", { name: /More sharing settings/ });
    await more.click();
    await more.blur();
    const wide = await dialog.evaluate((el) => [el, ...el.querySelectorAll("*")].filter((x) => x.scrollWidth > x.clientWidth + 1 && ["auto", "scroll"].includes(getComputedStyle(x).overflowX)).length);
    expect(wide).toBe(0);
    if (width === 390) {
      const small = await dialog.evaluate((el) => [...el.querySelectorAll("button,input,[role=combobox]")]
        .map((x) => ({ x, r: (x.closest("label") ?? x).getBoundingClientRect() }))
        .filter(({ r }) => r.width > 0 && (r.height < 43.5 || r.width < 43.5)).map(({ x, r }) => `${x.getAttribute("aria-label") ?? x.textContent} ${Math.round(r.width)}x${Math.round(r.height)}`));
      expect(small).toEqual([]);
    }
    const { violations } = await new AxeBuilder({ page }).include("[role=dialog]").analyze();
    expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)).toEqual([]);
  });
}
