import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ME } from "@/mocks/data/assetStore";
import { signIn } from "@/test/applicationHarness";
import { asked, show } from "./testSections";
import { drafts } from "./drafts";

beforeEach(() => signIn(ME, false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const MINE = "only=rows&f.scope=mine&f.status=draft";
const only = (...items: object[]) => http.get("*/assets/list", () => HttpResponse.json({ items, total: items.length }));

it("asks for the reader's drafts in each order, and for no more than it shows", async () => {
  for (const [settings, query] of [
    [{}, `${MINE}&sort=-updated&per_page=3`],
    [{ sort: "oldest", n: 10 }, `${MINE}&sort=updated&per_page=10`],
    [{ sort: "name" }, `${MINE}&sort=name&per_page=3`],
  ] as const) {
    const sent = show("drafts", drafts, settings);
    await screen.findAllByRole("listitem");
    expect(asked(sent, "/assets/list")).toEqual([query]);
    cleanup();
  }
});

it("says the name and when it was changed, and opens it", async () => {
  show("drafts", drafts, {}, only({ id: "a 1", name: "Spring plan", updated_at: new Date(Date.now() - 4 * 60_000).toISOString() }));
  const link = await screen.findByRole("link", { name: /Spring plan/ });
  expect(link).toHaveTextContent("Changed 4 min ago");
  expect(link).toHaveAttribute("href", expect.stringMatching(/\/assets\/a%201$/));
});

it("says what belongs in it while there is none", async () => {
  show("drafts", drafts, {}, only());
  expect(await screen.findByText("No drafts. Assets you mark as a draft appear here.")).toBeInTheDocument();
});
