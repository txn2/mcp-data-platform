import { expect, test, type Page } from "@playwright/test";
import { authenticate } from "../screenshots/helpers/auth";
import { changeAnswer } from "./helpers/answers";

// The logo stands on the middle line of the icons below it, and one that is
// wider than the bar starts 12 px from the left (#3638).

const logo = (width: number) => `data:image/svg+xml,${encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="24"><rect width="${width}" height="24" fill="#0b7285"/></svg>`)}`;
const LONG = "Northern Stores and Harbor Street Data Portal";

async function open(page: Page, width: number, title: string) {
  const own = logo(width);
  await changeAnswer(page, "/branding", { portal_title: title, portal_logo: own, portal_logo_light: own, portal_logo_dark: own });
  await authenticate(page);
  await expect(home(page)).toHaveAccessibleName(`${title}, go to Home`);
}
const home = (page: Page) => page.getByRole("banner").getByRole("button", { name: /, go to Home$/ });

/** Where the logo, the name, the icons of the bar, the page and the search field are. */
const places = (page: Page) => home(page).evaluate((button) => {
  const box = (e: Element) => { const { left, right, width } = e.getBoundingClientRect(); return { left, right, middle: left + width / 2 }; };
  const name = [...button.querySelectorAll("span")].find((s) => s.classList.contains("truncate"))!;
  const main = document.querySelector("main")!;
  return {
    logo: box(button.querySelector("img")!),
    name: { ...box(name), cut: name.scrollWidth > name.clientWidth },
    icons: [...document.querySelectorAll('nav[aria-label="Sections"] svg')].map((e) => box(e).middle),
    content: main.getBoundingClientRect().left + parseFloat(getComputedStyle(main).paddingLeft),
    search: box(document.querySelector('[role="combobox"]')!.parentElement!).left,
  };
});

for (const width of [768, 1440, 1920]) {
  test.describe(`${width} wide`, () => {
    test.use({ viewport: { width, height: 900 } });

    test("a square logo has the middle line of the icons, and the name starts with the page", async ({ page }) => {
      await open(page, 24, "ACME Portal");
      for (const change of ["Collapse sidebar", "Expand sidebar", null]) {
        const at = await places(page);
        expect(at.icons.length).toBeGreaterThan(5);
        for (const middle of at.icons) expect(Math.abs(middle - at.logo.middle)).toBeLessThanOrEqual(1);
        expect(Math.abs(at.name.left - at.content)).toBeLessThanOrEqual(1);
        if (change) await page.getByRole("button", { name: change }).click();
      }
    });

    test("a logo of 128 px and a long name are whole", async ({ page }) => {
      await open(page, 128, LONG);
      const at = await places(page);
      expect(at.logo.left).toBeCloseTo(12, 0);
      expect(at.logo.right - at.logo.left).toBeCloseTo(128, 0);
      expect(at.name.left).toBeGreaterThanOrEqual(at.logo.right + 8);
      expect(at.name.cut).toBe(false);
      expect(at.name.right).toBeLessThanOrEqual(at.search);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
    });
  });
}
