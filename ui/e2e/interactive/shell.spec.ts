import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";
import { portalNavItems } from "../../src/components/layout/nav/navItems";

// The frame around every page (#3290) and the one search (#3291), as somebody
// uses them: with a mouse, with the keyboard alone, and on a phone.

const PHONE = { width: 390, height: 844 };
const bar = (page: Page) => page.getByRole("navigation", { name: "Sections" });
const field = (page: Page) => page.getByRole("combobox", { name: "Search everything" });

async function noViolations(page: Page) {
  const { violations } = await new AxeBuilder({ page }).exclude("iframe").analyze();
  expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(", ")}`)).toEqual([]);
}

test.describe("the sections", () => {
  test("the bar starts with seven of them, and keeps what a person chose before, with Chat once (#3641, #3709, #3602)", async ({ page }) => {
    await authenticate(page);
    const names = () => bar(page).getByRole("button").evaluateAll((all) => all.map((b) => b.querySelector("span.line-clamp-2")?.textContent).filter(Boolean));
    await expect.poll(names).toEqual(["Home", "Inbox", "Chat", "Work", "Projects", "Assets", "Resources", "Favorites", "More", "Admin"]);
    // Insights to review are counted on their own page, not in the bar (#3600).
    await expect(bar(page).getByRole("button", { name: "More", exact: true })).toBeVisible();
    await page.evaluate(() => localStorage.setItem("portal-bar", '["/", "/my-work", "/knowledge", "/sites"]'));
    await page.reload();
    await expect.poll(names).toEqual(["Home", "Chat", "Work", "Sites", "Knowledge", "Favorites", "More", "Admin"]);
  });

  test("every one of them opens from All sections, under its own name", async ({ page }) => {
    test.setTimeout(120_000);
    await authenticate(page);
    for (const s of portalNavItems) {
      await bar(page).getByRole("button", { name: /^More/ }).click();
      const panel = page.getByRole("dialog", { name: "All sections" });
      await panel.getByRole("button", { name: s.label }).filter({ hasText: s.purpose }).click();
      await expect(panel).toHaveCount(0);
      await expect(page).toHaveURL(new RegExp(`/portal${s.path === "/" ? "/?" : s.path}$`));
      await expect(page.locator("h1").filter({ hasText: s.label })).toHaveCount(1);
    }
  });

  test("one that is pinned stands in the bar, and is there after a reload", async ({ page }) => {
    await authenticate(page);
    await expect(bar(page).getByRole("button", { name: "Sites" })).toHaveCount(0);
    await bar(page).getByRole("button", { name: /^More/ }).click();
    await page.getByRole("dialog").getByRole("button", { name: /^Pin Sites/ }).click();
    await page.keyboard.press("Escape");
    await expect(bar(page).getByRole("button", { name: "Sites" })).toBeVisible();
    await page.reload();
    await expect(bar(page).getByRole("button", { name: "Sites" })).toBeVisible();
  });

  test("the panel of a section can be hidden, stays hidden, and comes back", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/admin/keys");
    const panel = page.getByRole("complementary", { name: "Admin menu" });
    await expect(panel.getByRole("button", { name: "Keys" })).toHaveAttribute("aria-current", "page");
    await panel.getByRole("button", { name: /Hide/ }).click();
    await expect(panel).toHaveCount(0);
    await page.reload();
    await expect(page.locator("h1")).toHaveText("Keys");
    await expect(panel).toHaveCount(0);
    await page.getByRole("button", { name: "Admin menu", exact: true }).click();
    await expect(panel).toBeVisible();
  });

  test("only Admin opens with its panel, and every section keeps its own choice (#3619)", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/knowledge/pages");
    const pages = page.getByRole("complementary", { name: "Page topics" });
    const open = page.getByRole("button", { name: "Page topics", exact: true });
    await expect(open).toBeVisible();
    await expect(pages).toHaveCount(0);
    await open.click();
    await expect(pages).toBeVisible();
    await page.goto("/portal/projects");
    await expect(page.locator("h1")).toHaveText("Projects");
    await expect(page.getByRole("complementary", { name: "Your projects" })).toHaveCount(0);
    await page.goto("/portal/admin/settings/email");
    await expect(page.getByRole("complementary", { name: "Admin menu" })).toBeVisible();
  });

  test("what a section is for is said when it is asked for, and not before", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/resources");
    const note = page.getByTestId("about-this-page");
    await expect(page.locator("h1")).toHaveText("Resources");
    await expect(note).toHaveCount(0);
    await page.getByRole("button", { name: "About this page" }).click();
    await expect(note).toContainText(portalNavItems.find((s) => s.path === "/resources")!.purpose);
    await page.reload();
    await note.getByRole("button", { name: "Hide" }).click();
    await expect(note).toHaveCount(0);
  });
});

test.describe("leaving with something unsaved", () => {
  test("asks, stays with what was typed, and leaves when told to", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/collections");
    await page.getByText("Q4 Performance Review").first().click();
    await page.getByRole("button", { name: "Edit" }).first().click();
    const name = page.getByLabel(/^Name/).first();
    await name.fill("Renamed and not saved");

    await bar(page).getByRole("button", { name: /^Projects/ }).click();
    const question = page.getByRole("dialog", { name: "Leave without saving?" });
    await expect(question.getByRole("button", { name: "Keep editing" })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(question).toHaveCount(0);
    await expect(name).toHaveValue("Renamed and not saved");

    await page.goBack();
    await expect(question).toBeVisible();
    await question.getByRole("button", { name: "Keep editing" }).click();
    await expect(name).toHaveValue("Renamed and not saved");

    await bar(page).getByRole("button", { name: /^Projects/ }).click();
    await question.getByRole("button", { name: "Leave without saving" }).click();
    await expect(page).toHaveURL(/\/portal\/projects$/);
  });
});

test.describe("search", () => {
  test("with the keyboard alone: finds, moves, opens, and remembers", async ({ page }) => {
    await authenticate(page);
    await page.keyboard.press("ControlOrMeta+k");
    await expect(field(page)).toBeFocused();
    await page.keyboard.type("revenue");
    const all = page.getByRole("option", { name: /^All results for/ });
    await expect(all).toBeVisible();
    await expect(page.getByRole("option", { name: /Revenue Definition/ })).toBeVisible();
    await noViolations(page);
    await page.keyboard.press("ArrowUp");
    await expect(field(page)).toHaveAttribute("aria-activedescendant", (await all.getAttribute("id"))!);
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/portal\/search\?q=revenue/);
    await expect(page.locator("h1")).toHaveText("“revenue”");
    await noViolations(page);

    await page.goto("/portal/");
    await field(page).click();
    await expect(page.getByRole("option", { name: "revenue", exact: true })).toBeVisible();
  });

  test("goes to a page by its name, and Escape clears before it closes", async ({ page }) => {
    await authenticate(page);
    await field(page).click();
    await page.keyboard.type("perso");
    await page.keyboard.press("Escape");
    await expect(field(page)).toHaveValue("");
    await expect(page.getByRole("listbox")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("listbox")).toHaveCount(0);
    await page.keyboard.type("perso");
    await page.getByRole("option", { name: "Personas In Admin", exact: true }).click();
    await expect(page).toHaveURL(/\/portal\/admin\/personas/);
  });

  test("finds a tab and a single setting, says where each is, and opens it (#3640)", async ({ page }) => {
    await authenticate(page);
    await field(page).fill("memory");
    const portal = page.getByRole("group", { name: "Portal" });
    await expect(portal.getByRole("option").first()).toHaveText(/^MemoryIn Knowledge$/);
    await field(page).press("Enter");
    await expect(page).toHaveURL(/\/portal\/knowledge\/memory$/);
    for (let i = 0; i < 2; i++) {
      await field(page).fill("sender address");
      await expect(portal.getByRole("option").first()).toHaveText(/^Sender addressIn Settings, Email$/);
      await field(page).press("Enter");
      await expect(page.locator('[data-setting="from"] :focus')).toBeVisible();
      await expect(page).toHaveURL(/\/portal\/admin\/settings\/email$/);
    }
    await page.goto("/portal/search?q=storage");
    await expect(page.getByRole("region", { name: "Portal" }).getByRole("link").first()).toBeVisible();
    await noViolations(page);
  });

  test("a result opens, and Back returns to the same results", async ({ page }) => {
    await authenticate(page);
    await page.goto("/portal/search?q=revenue");
    await page.getByRole("link", { name: /Q3 Revenue Dashboard/ }).or(page.getByRole("button", { name: /^Q3 Revenue Dashboard/ })).first().click();
    await expect(page).toHaveURL(/\/portal\/assets\//);
    await page.goBack();
    await expect(page.locator("h1")).toHaveText("“revenue”");
  });

  test("words are drawn as words, whatever they are", async ({ page }) => {
    await authenticate(page);
    const words = `<img src=x onerror="window.ran=1"> "a" & (b`;
    await page.goto(`/portal/search?q=${encodeURIComponent(words)}`);
    await expect(page.locator("h1")).toContainText("<img src=x");
    expect(await page.evaluate(() => (window as unknown as { ran?: number }).ran)).toBeUndefined();
  });
});

test.describe("on a phone", () => {
  test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

  test("the bar below, All sections and search all work, and nothing is wider than the screen", async ({ page }) => {
    await authenticate(page);
    await expect(bar(page).getByRole("button")).toHaveCount(4);
    await noViolations(page);
    await bar(page).getByRole("button", { name: /^More/ }).tap();
    const sheet = page.getByRole("dialog", { name: "All sections" });
    await expect(sheet).toBeVisible();
    await noViolations(page);
    await sheet.getByRole("button", { name: /^Administration/ }).tap();
    await page.getByRole("dialog", { name: "Admin menu" }).getByRole("button", { name: "Keys" }).tap();
    await expect(page.locator("h1")).toHaveText("Keys");

    await page.getByRole("banner").getByRole("button", { name: "Search", exact: true }).tap();
    await expect(field(page)).toBeFocused();
    await field(page).fill("revenue");
    await page.getByRole("option", { name: /^All results for/ }).tap();
    await expect(page.locator("h1")).toHaveText("“revenue”");
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
    for (const b of await bar(page).getByRole("button").all()) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  });
});

test.describe("when something is wrong", () => {
  test("no connection is said over the page, which stays", async ({ page, context }) => {
    await authenticate(page);
    await context.setOffline(true);
    await expect(page.getByText("No connection.")).toBeVisible();
    await expect(page.locator("h1")).toHaveText("Home");
    await context.setOffline(false);
    await expect(page.getByText("No connection.")).toHaveCount(0);
  });
});
