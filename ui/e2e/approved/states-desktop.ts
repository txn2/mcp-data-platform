import type { Page } from "@playwright/test";

import type { ApprovedState } from "./states";

const SETUP = "/portal/desktop";
const SIGN_IN = `${SETUP}/sign-in`;
const SETTINGS = "/portal/settings";
const PERSON = "/portal/admin/users/david.park%40example.com";

const MAC = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36";
const LINUX = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36";
const PHONE = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Mobile/15E148 Safari/604.1";

/** The portal is drawn from this machine, whose address no reader would see. */
const asDeployed = (page: Page) => page.evaluate(() => {
  const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (texts.nextNode()) texts.currentNode.nodeValue = texts.currentNode.nodeValue!.replace(location.origin, "https://data.example.com").replace(location.host, "data.example.com");
});

/** Opens the page again as another device, since what it offers depends on that. */
const on = (userAgent: string, shows: string) => async (page: Page) => {
  await page.addInitScript((agent) => Object.defineProperty(navigator, "userAgent", { get: () => agent }), userAgent);
  await page.reload();
  await page.getByText(shows).filter({ visible: true }).first().waitFor();
  await asDeployed(page);
};

const press = (name: string) => (page: Page) => page.getByRole("button", { name, exact: true }).click();

/** An address of the app would leave the browser, so it is not followed here. */
const stayHere = (page: Page) => page.evaluate(() => document.addEventListener("click", (e) => { if ((e.target as Element).closest("a[href^='plexara:']")) e.preventDefault(); }));

const part = (id: string) => (page: Page) => page.locator(`#${id}`);
const card = (page: Page) => page.locator("[data-slot=card]").filter({ hasText: "Desktop app" });
const removeFirst = (name: string) => async (page: Page) => {
  await page.getByRole("button", { name: `Remove ${name}` }).click();
  await page.getByRole("button", { name: "Remove computer" }).waitFor();
};

// The desktop app, what it alerts to, and what it needs of the portal (#3720, #3606, #3601).
export const desktop: ApprovedState[] = [
  { ticket: 3720, name: "desktop-page", path: SETUP, shows: "Download and install the app", then: on(MAC, "Download for Apple silicon"), height: 1000, tall: 1250 },
  { ticket: 3720, name: "desktop-page-linux", path: SETUP, shows: "Download and install the app", then: on(LINUX, "Download AppImage"), height: 1000, tall: 1250 },
  {
    ticket: 3720, name: "desktop-page-not-opened", path: SETUP, shows: "Download and install the app", height: 1000, tall: 1250,
    then: async (page) => {
      await on(MAC, "Download for Apple silicon")(page);
      await stayHere(page);
      await page.getByRole("link", { name: "Set up the app" }).click();
      await page.getByText("Did the app not open?").waitFor();
    },
  },
  { ticket: 3720, name: "desktop-page-phone", path: SETUP, shows: "Plexara Desktop", then: on(PHONE, "does not run on phones") },
  { ticket: 3720, name: "desktop-page-long-name", path: SETUP, shows: "Download and install the app", kept: { "mock-desktop": "long" }, then: on(MAC, "Download for Apple silicon"), height: 1080, tall: 1300 },
  { ticket: 3720, name: "desktop-page-turned-off", path: SETUP, shows: "is turned off for", kept: { "mock-desktop": "off" } },

  { ticket: 3720, name: "desktop-sign-in", path: SIGN_IN, shows: "as Sarah Chen?" },
  { ticket: 3720, name: "desktop-sign-in-long-computer", path: SIGN_IN, shows: "as Sarah Chen?", kept: { "mock-desktop-sign-in": "long" } },
  { ticket: 3720, name: "desktop-sign-in-done", path: SIGN_IN, shows: "as Sarah Chen?", then: async (page) => { await press("Continue")(page); await page.getByText("You can go back to").waitFor(); } },
  { ticket: 3720, name: "desktop-sign-in-canceled", path: SIGN_IN, shows: "as Sarah Chen?", then: async (page) => { await press("Cancel")(page); await page.getByText("The sign-in was canceled").waitFor(); } },
  { ticket: 3720, name: "desktop-sign-in-refused", path: SIGN_IN, shows: "Sign-in failed.", kept: { "mock-desktop-sign-in": "refused" } },
  { ticket: 3720, name: "desktop-sign-in-failed", path: SIGN_IN, shows: "Something went wrong", kept: { "mock-desktop-sign-in": "failed" } },
  { ticket: 3720, name: "desktop-sign-in-over", path: SIGN_IN, shows: "no longer valid", kept: { "mock-desktop-sign-in": "over" } },

  { ticket: 3720, name: "settings", path: SETTINGS, shows: "DESKTOP-7QK2M4", height: 1830, tall: 1400 },
  { ticket: 3720, name: "settings-computers", path: SETTINGS, shows: "DESKTOP-7QK2M4", part: part("desktop") },
  { ticket: 3720, name: "settings-no-computer", path: SETTINGS, shows: "You are not signed in to it on any computer", kept: { "mock-devices": "none" }, part: part("desktop") },
  { ticket: 3720, name: "settings-computers-not-loaded", path: SETTINGS, shows: "could not be loaded", kept: { "mock-devices": "failed" }, part: part("desktop") },
  { ticket: 3720, name: "settings-remove-computer", path: SETTINGS, shows: "DESKTOP-7QK2M4", then: removeFirst("DESKTOP-7QK2M4") },

  { ticket: 3752, name: "settings-alerts", path: SETTINGS, shows: "Quiet hours", kept: { "mock-alert-zone": "UTC" }, part: part("alerts"), height: 1100, tall: 1320 },
  { ticket: 3752, name: "settings-alerts-other-time-zone", path: SETTINGS, shows: "This device uses UTC", kept: { "mock-alert-zone": "America/Chicago" }, part: part("alerts"), height: 1100, tall: 1320 },
  { ticket: 3752, name: "settings-alerts-test-sent", path: SETTINGS, shows: "Quiet hours", then: async (page) => { await press("Send a test")(page); await page.getByText("A test alert was sent").waitFor(); }, part: part("alerts"), height: 1100, tall: 1320 },
  { ticket: 3752, name: "settings-alerts-test-not-sent", path: SETTINGS, shows: "Quiet hours", kept: { "mock-devices": "none" }, then: async (page) => { await press("Send a test")(page); await page.getByText("No test alert was sent").waitFor(); }, part: part("alerts"), height: 1100, tall: 1320 },

  { ticket: 3720, name: "user-computers", path: PERSON, shows: "david-laptop", then: (page) => card(page).scrollIntoViewIfNeeded(), height: 1250 },
  { ticket: 3720, name: "user-no-computer", path: PERSON, shows: "Not signed in to Plexara Desktop", kept: { "mock-devices": "none" }, part: card },
  { ticket: 3720, name: "user-remove-computer", path: PERSON, shows: "david-laptop", then: removeFirst("RECEPTION-PC") },

  { ticket: 3601, name: "live-updates-lost", path: "/portal/feedback", shows: "Live updates are interrupted.", kept: { "mock-live": "lost" } },
];
