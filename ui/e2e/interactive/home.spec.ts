import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";

// Home (#3305), as a person starts the day with it: what waits, and the way
// back to what they had open.

const part = (page: Page, name: string) => page.getByRole("region", { name });

async function open(page: Page) {
  await authenticate(page);
  await page.goto("/portal/");
  await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
}

/** Reads every widget, which each do when they come near the screen. Those below are moved by it. */
async function readAll(page: Page) {
  await expect(page.locator("[data-widget]")).toHaveCount(9);
  for (const widget of await page.locator("[data-widget]").all()) {
    await widget.scrollIntoViewIfNeeded();
    await expect(widget.locator("[data-slot=skeleton]")).toHaveCount(0);
  }
}

test("a request that waits opens where it is answered, by keyboard", async ({ page }) => {
  await open(page);
  await part(page, "Waiting for you").getByRole("link", { name: /wants to edit it/ }).press("Enter");
  await expect(page).toHaveURL(/\/feedback\?open=access_request-ar-1#waiting$/);
  await expect(page.getByRole("heading", { level: 2, name: "Q4 Revenue Dashboard" }).first()).toBeFocused();
  await page.goBack();
  await expect(page.getByRole("heading", { name: "Home", level: 1 })).toBeVisible();
});

test("the rest of what waits is in the Inbox", async ({ page }) => {
  await open(page);
  await part(page, "Waiting for you").getByRole("link", { name: /more in your Inbox$/ }).click();
  await expect(page.getByRole("tab", { name: /^Waiting for you/, selected: true })).toBeVisible();
});

test("one part that fails leaves the others", async ({ page }) => {
  await page.addInitScript(() => {
    const real = window.fetch;
    // Every read of the list fails until "Try again" is pressed.
    let failing = true;
    document.addEventListener("click", () => { failing = false; }, true);
    window.fetch = (...args) => (/\/portal\/favorites(\?|$)/.test(String(args[0])) && failing ? Promise.resolve(new Response("{}", { status: 500 })) : real(...args));
  });
  await open(page);
  const favorites = part(page, "Favorites");
  // A widget below the screen is read when it comes near.
  await favorites.scrollIntoViewIfNeeded();
  await expect(favorites.getByRole("button", { name: "Try again" })).toBeVisible({ timeout: 20_000 });
  await expect(part(page, "Waiting for you").getByRole("listitem")).toHaveCount(5);
  await favorites.getByRole("button", { name: "Try again" }).click();
  await expect(favorites.getByRole("link").first()).toBeVisible();
});

/** The pairs of widgets that cover each other, and whether the page scrolls sideways. */
const layout = (page: Page) =>
  page.evaluate(() => {
    const boxes = [...document.querySelectorAll<HTMLElement>("[data-widget]")].filter((e) => e.offsetHeight > 0).map((e) => ({ kind: e.dataset["widget"], r: e.getBoundingClientRect() }));
    const over = boxes.flatMap((a, i) => boxes.slice(i + 1).filter((b) => a.r.left < b.r.right - 1 && b.r.left < a.r.right - 1 && a.r.top < b.r.bottom - 1 && b.r.top < a.r.bottom - 1).map((b) => `${a.kind}/${b.kind}`));
    return { widgets: boxes.length, over, sideways: document.documentElement.scrollWidth > window.innerWidth || boxes.some((b) => b.r.right > window.innerWidth) };
  });

const LONG = "Quarterly_reporting_of_all_stores_in_the_northern_region_without_a_single_space and then some more words";

// Dragging, the settings and what is saved are in HomePage.test.tsx and, on the
// real server, in e2e/home. Here is what only a browser can tell.
for (const width of [390, 768, 1024, 1440, 1920]) {
  test(`nothing covers another widget at ${width} pixels, with long names`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.addInitScript((name) => {
      const real = window.fetch;
      window.fetch = async (...args) => {
        const answer = await real(...args);
        if (!/\/portal\/(recents|favorites|projects\/list|waiting|shared-items)/.test(String(args[0]))) return answer;
        const body = (await answer.text()).replace(/"(name|title)":"[^"]*"/g, `"$1":"${name}"`);
        return new Response(body, { status: answer.status, headers: { "Content-Type": "application/json" } });
      };
    }, LONG);
    await open(page);
    // One far below the screen is read once it comes near.
    await part(page, "Recently opened").scrollIntoViewIfNeeded();
    await expect(part(page, "Recently opened").getByRole("link", { name: /Quarterly_reporting/ }).first()).toBeVisible();
    await expect.poll(() => layout(page)).toEqual({ widgets: 9, over: [], sideways: false });
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await expect.poll(() => layout(page)).toEqual({ widgets: 9, over: [], sideways: false });
  });
}

for (const [width, height] of [[390, 844], [1024, 700]] as const) {
  test(`the settings are within the screen at ${width} by ${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await open(page);
    await readAll(page);
    for (const name of ["Waiting for you", "Calendar", "Recently opened", "Sites shared with you"]) {
      const dots = page.getByRole("button", { name: `Settings of ${name}` });
      await dots.scrollIntoViewIfNeeded();
      await dots.click();
      const panel = page.getByRole("dialog", { name: `Settings of ${name}` });
      await expect(panel.getByRole("button", { name: "Remove from Home" })).toBeInViewport({ ratio: 1 });
      await expect(panel.getByRole("button", { name: "Close" })).toBeInViewport({ ratio: 1 });
      await page.keyboard.press("Escape");
      await expect(panel).toHaveCount(0);
      await expect(dots).toBeFocused();
    }
  });
}

test("nothing slides with reduced motion, and the widgets make room without it", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  const work = (await part(page, "My work").boundingBox())!;
  await page.mouse.move(work.x + 200, work.y + 14);
  await page.mouse.down();
  await page.mouse.move(work.x + 100, work.y - 80, { steps: 4 });
  const slides = () => part(page, "Projects").evaluate((e) => getComputedStyle(e).transitionProperty);
  expect(await slides()).toBe("none");
  await page.emulateMedia({ reducedMotion: "no-preference" });
  expect(await slides()).toContain("transform");
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(page.getByTestId("home-slot")).toHaveCount(0);
});

test("the right edge changes the width, and the page asks before the change is lost", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  const calendar = part(page, "Calendar");
  const before = (await calendar.boundingBox())!;
  const edge = (await page.getByTestId("home-edge-Waiting for you").boundingBox())!;
  await page.mouse.move(edge.x + 7, edge.y + edge.height / 2);
  await page.mouse.down();
  await page.mouse.move(edge.x - 300, edge.y + edge.height / 2, { steps: 6 });
  await page.mouse.up();
  await expect.poll(async () => (await part(page, "Waiting for you").boundingBox())!.width).toBeLessThan(700);
  expect((await calendar.boundingBox())!.x).toBeCloseTo(before.x, 0);
  await page.locator("nav").first().getByText("Projects", { exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Leave without saving?" })).toBeVisible();
});

test("the settings of a widget low on the screen leave its three dots free", async ({ page }) => {
  await open(page);
  await readAll(page);
  const all = page.getByRole("button", { name: /^Settings of / });
  for (const width of [768, 1024, 1440]) {
    await page.setViewportSize({ width, height: 820 });
    for (const dots of await all.all()) {
      await dots.evaluate((el) => el.scrollIntoView({ block: "end" }));
      await dots.click();
      const panel = page.getByRole("dialog", { name: /^Settings of / });
      await expect(panel).toBeInViewport({ ratio: 0.99 });
      const free = await dots.evaluate((el) => {
        const { left, top, width: w, height: h } = el.getBoundingClientRect();
        return [[2, 2], [w - 2, 2], [2, h - 2], [w - 2, h - 2]].every(([x = 0, y = 0]) => el.contains(document.elementFromPoint(left + x, top + y)));
      });
      expect(free, `${await dots.getAttribute("aria-label")} at ${width}px`).toBe(true);
      await page.keyboard.press("Escape");
      await expect(panel).toHaveCount(0);
    }
  }
});
