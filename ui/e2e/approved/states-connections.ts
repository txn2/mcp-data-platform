import { expect, type Page } from "@playwright/test";

import type { ApprovedState } from "./states";

// A connection whose requests are signed for AWS (#3754), and the environments
// of an application as its owner sees them who is not an administrator
// (#3753). The application is in src/mocks/data/appsOwner.ts.

const NEW = "/portal/admin/connections/new?kind=api";
const QUEUES = "https://sqs.eu-central-1.amazonaws.com";

const choose = async (page: Page, field: RegExp, choice: RegExp) => {
  await page.getByRole("combobox", { name: field }).click();
  await page.getByRole("option", { name: choice }).first().click();
};

/** Fills in the form of a connection to a queue service. */
const signed = (secret: string) => async (page: Page) => {
  await page.getByLabel(/^URL/).fill(QUEUES);
  await page.getByLabel(/^Name/).fill("order-queues");
  await choose(page, /^Authentication/, /^AWS/);
  await choose(page, /^Region/, /^eu-central-1/);
  await choose(page, /^Service/, /^sqs/);
  await page.getByLabel(/^Access key ID/).fill("AKIAIOSFODNN7EXAMPLE");
  await page.getByLabel(/^Secret access key/).fill(secret);
};

const refused = async (page: Page) => {
  await signed("wJalrXUtnFEMI")(page);
  await page.getByRole("button", { name: "Test", exact: true }).click();
  await expect(page.getByText("The secret access key does not match the access key ID.").first()).toBeVisible();
};

const OWNER = { "mock-persona": "analyst" };
const VISITS = "/portal/applications/app-visits/overview";
const menuOfDev = (page: Page) => page.getByRole("button", { name: "More actions for dev" }).click();
const askToPromote = async (page: Page) => {
  await page.getByRole("button", { name: /^Ask to promote release 5 to test/ }).click();
  await expect(page.getByRole("dialog").getByText("What changes in test")).toBeVisible();
};

export const connections: ApprovedState[] = [
  { ticket: 3754, name: "sign-in-with-aws", path: NEW, shows: "Authentication", height: 1700, tall: 2900, then: signed("wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY") },
  { ticket: 3754, name: "aws-key-refused", path: NEW, shows: "Authentication", height: 1700, tall: 3300, then: refused },
  { ticket: 3753, name: "environments-for-the-owner", path: VISITS, shows: "Ask to promote release 5 to test", kept: { ...OWNER, "mock-apps": "visits" }, height: 1100, tall: 1700 },
  { ticket: 3753, name: "first-environment-menu", path: VISITS, shows: "Ask to promote release 5 to test", kept: { ...OWNER, "mock-apps": "visits" }, height: 1100, tall: 1700, then: menuOfDev },
  { ticket: 3753, name: "ask-to-promote", path: VISITS, shows: "Ask to promote release 5 to test", kept: { ...OWNER, "mock-apps": "visits" }, height: 1100, tall: 1300, then: askToPromote },
  { ticket: 3753, name: "promotion-waits", path: VISITS, shows: "Waiting for approval", kept: { ...OWNER, "mock-apps": "visits-waiting" }, height: 1100, tall: 1700 },
  { ticket: 3753, name: "promotion-approved", path: VISITS, shows: "Promote release 5 to test", kept: { ...OWNER, "mock-apps": "visits-approved" }, height: 1100, tall: 1700 },
];
