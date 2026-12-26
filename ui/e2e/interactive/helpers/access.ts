import { expect, type Page } from "@playwright/test";
import { authenticate } from "../../screenshots/helpers/auth";

// What the specs of the pages under People and access share.

/** Opens a page of the portal as an administrator, and waits for its title. */
export async function openAdmin(page: Page, path: string, title: string) {
  await authenticate(page);
  await page.goto(`/portal/admin/${path}`);
  await expect(page.getByRole("heading", { name: title, level: 1 })).toBeVisible();
}

/** Every request of this kind fails. The mock answers come from inside the page, so a failure is made there too. */
export async function failing(page: Page, method: string, part: string) {
  await page.addInitScript(([wanted, text]) => {
    const real = window.fetch;
    window.fetch = (input, init) => {
      const url = input instanceof Request ? input.url : String(input);
      const is = (init?.method ?? "GET") === wanted && url.includes(text!);
      return is ? Promise.resolve(new Response(JSON.stringify({ title: "failed", detail: "the database did not answer", status: 500 }), { status: 500, headers: { "Content-Type": "application/problem+json" } })) : real(input, init);
    };
  }, [method, part]);
}

/** Chooses one thing in a field that is searched. A field that takes several keeps its list open, so it is closed. */
export async function pick(page: Page, field: string | RegExp, text: string, option: RegExp, several = false) {
  await page.getByRole("combobox", { name: field }).click();
  await page.getByRole("combobox", { name: field }).fill(text);
  await page.getByRole("option", { name: option }).first().click();
  if (several) await page.keyboard.press("Escape");
}

export async function fitsPhone(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}
