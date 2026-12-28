import { cleanup, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { SiteRow } from "@/api/sites/siteList";
import { ME, resetSites } from "@/mocks/data/siteStore";
import { signIn } from "@/test/applicationHarness";
import { settingsOf, asked, show } from "./testSections";
import { sites } from "./sites";

beforeEach(() => {
  signIn(ME, true);
  resetSites();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const row = (more: Partial<SiteRow>): SiteRow => ({ id: "s1", name: "store-finder", description: "", owner_email: ME, created_at: "", status: [], address: "https://stores.example.com/", more_addresses: 0, open_to: "anyone", requests_24h: 20_400, environments: [{ name: "prod", release: 18, status: "online" }], picture_of: "prod", projects: [], attributes: [], manage: true, own: true, delete: true, ...more });
const page = (...items: SiteRow[]) => ({ items, total: items.length });
const only = (...items: SiteRow[]) => http.get("*/sites/list", () => HttpResponse.json(page(...items)));

it("asks for what each setting says", async () => {
  for (const [settings, query] of [
    [{}, `f.owner=${ME}&sort=-requests&per_page=5`],
    [{ show: "all", sort: "name", n: 10 }, "sort=name&per_page=10"],
    [{ show: "attention" }, "f.attention=yes&sort=-requests&per_page=5"],
  ] as const) {
    const sent = show("sites", sites, settings);
    await screen.findAllByRole("listitem");
    expect(asked(sent, "/sites/list")).toEqual([query]);
    cleanup();
  }
});

it("says the address, the state and the requests, and a domain problem in red", async () => {
  show("sites", sites, {}, only(row({}), row({ id: "s2", name: "marketing", status: [{ kind: "domain" }, { kind: "behind", environment: "prod" }] }), row({ id: "s3", name: "careers", address: "", status: [{ kind: "new" }] })));
  const [good, bad, fresh] = await screen.findAllByRole("listitem");
  expect(good).toHaveTextContent("stores.example.com · Up to date20,400 requests");
  expect(screen.getByText("Domain problem and 1 more").parentElement).toHaveClass("text-destructive");
  expect(bad).toHaveTextContent("requests");
  expect(fresh).toHaveTextContent("No public address yet · Nothing published yet");
  expect(screen.getByText("Nothing published yet").parentElement).not.toHaveClass("text-destructive");
});

it("shows the sites as pictures, with a sign where there is none", async () => {
  show("sites", sites, { look: "pics" }, only(row({}), row({ id: "s2", name: "careers", picture_of: "", requests_24h: 0 })));
  const link = await screen.findByRole("link", { name: /store-finder/ });
  expect(link).toHaveTextContent("Up to date · 20,400 requests");
  expect(link).toHaveAttribute("href", expect.stringMatching(/\/sites\/store-finder$/));
  expect(screen.getByRole("link", { name: /careers/ }).querySelector("svg")).not.toBeNull();
});

it("neither shows nor offers requests where they are not counted", async () => {
  const uncounted = row({ requests_24h: undefined });
  show("sites", sites, {}, only(uncounted));
  expect(await screen.findByRole("listitem")).not.toHaveTextContent("request");
  const offers = (setting: string, choice?: string, data = page(uncounted)) => sites.offers!(setting, choice, settingsOf("sites"), data as never);
  expect([offers("requests"), offers("sort", "requests")]).toEqual([false, false]);
  expect([offers("sort", "name"), offers("sort"), offers("look", "pics")]).toEqual([true, true, true]);
  expect([offers("requests", undefined, page(row({}))), offers("sort", "requests", page(row({ requests_24h: 0 }))), offers("requests", undefined, page())]).toEqual([true, true, true]);
  cleanup();
  show("sites", sites, { requests: false }, only(row({})));
  expect(await screen.findByRole("listitem")).not.toHaveTextContent("request");
});

it("says what belongs in it while it is empty", async () => {
  show("sites", sites, {}, only());
  expect(await screen.findByText("You have no sites yet.")).toBeInTheDocument();
  cleanup();
  show("sites", sites, { show: "attention" }, only());
  await waitFor(() => expect(screen.getByText("No site needs attention.")).toBeInTheDocument());
});
