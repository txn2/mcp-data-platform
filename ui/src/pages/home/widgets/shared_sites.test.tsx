import { cleanup, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { signIn } from "@/test/applicationHarness";
import { sharedSites } from "./shared_sites";
import { show } from "./testSections";

const SITES = [
  { site: "store-finder", environment: "prod", address: "https://stores.example.com/", online: true },
  { site: "recruiting", environment: "dev", address: "https://jobs.example.com/", online: false, message: "Back on Monday." },
  { site: "shift-board", environment: "prod", address: "https://shifts.example.com/", online: false, owner_email: "lisa.chang@example.com" },
  { site: "spring", environment: "prod", address: "", online: true },
  { site: "old-tool", environment: "qa", address: "javascript:alert(1)", online: true },
];
const answer = (environments: object[]) => http.get("*/portal/shared-sites", () => HttpResponse.json({ environments }));

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const row = async (name: string) => (await screen.findByText(name)).closest("li")!;

it("opens a site in a new tab, and says why one does not open", async () => {
  show("shared_sites", sharedSites, {}, answer(SITES));
  const link = await screen.findByRole("link", { name: /store-finder/ });
  expect(link).toHaveAttribute("href", "https://stores.example.com/");
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  expect(link).toHaveTextContent("prod · stores.example.com");
  expect(link).toHaveTextContent(/Open/);
  const offline = await row("recruiting");
  expect(offline).toHaveTextContent("dev · Back on Monday.");
  expect(offline).toHaveTextContent(/Offline$/);
  const quiet = await row("shift-board");
  await waitFor(() => expect(quiet).toHaveTextContent("prod · Contact Lisa Chang for details."));
  expect(await row("spring")).toHaveTextContent("The owner is still setting up this site.");
  // Neither an offline site nor an address that is no website is a link.
  expect(screen.getAllByRole("link")).toHaveLength(1);
});

it("leaves out offline sites when they are off, before it counts", async () => {
  show("shared_sites", sharedSites, { offline: false, n: 3 }, answer(SITES));
  await screen.findByText("store-finder");
  expect(within(screen.getByRole("list")).getAllByRole("listitem").map((li) => li.querySelector("bdi")!.textContent)).toEqual(["store-finder", "spring", "old-tool"]);
});

it("says that no site is shared", async () => {
  show("shared_sites", sharedSites, {}, answer([]));
  expect(await screen.findByText("No site has been shared with you.")).toBeInTheDocument();
});
