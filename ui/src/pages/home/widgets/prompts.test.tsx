import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { MOCK_ME as ME } from "@/mocks/data/accessPeople";
import { signIn } from "@/test/applicationHarness";
import { asked, settingsOf, show } from "./testSections";
import { prompts } from "./prompts";

beforeEach(() => signIn(ME, false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const at = new Date(Date.now() - 4 * 60_000).toISOString();
const row = (more: object) => ({ id: "p1", name: "weekly", display_name: "Weekly sales", description: "Sums up last week.", scope: "personal", personas: [], mine: true, library: false, runs: 42, updated_at: at, ...more });
const only = (known: boolean, ...items: object[]) => http.get("*/prompts/list", () => HttpResponse.json({ items, total: items.length, use_known: known }));

it("asks for what each setting says", async () => {
  for (const [settings, query] of [
    [{}, "usable=true&sort=-runs&per_page=5"],
    [{ show: "mine", sort: "updated", n: 3 }, "usable=true&show=mine&sort=-changed&per_page=3"],
    [{ show: "library", sort: "name" }, "usable=true&show=library&sort=name&per_page=5"],
  ] as const) {
    const sent = show("prompts", prompts, settings);
    await screen.findAllByRole("listitem");
    expect(asked(sent, "/prompts/list")).toEqual([query]);
    cleanup();
  }
});

it("says what each does, who has it and how often it was run", async () => {
  show("prompts", prompts, {}, only(true,
    row({}), row({ id: "p2", display_name: "", runs: 1, scope: "global", mine: false, library: true, description: "" }),
    row({ id: "p3", display_name: "Opening", scope: "persona", personas: ["store"], persona_titles: { store: "Store managers" }, library: true }),
    row({ id: "p4", display_name: "Stock", mine: false, shared_by: "marcus.johnson@example.com" })));
  expect(await screen.findByText("Shared by Marcus Johnson")).toBeInTheDocument();
  const rows = screen.getAllByRole("listitem").map((r) => r.textContent);
  expect(rows).toEqual(["Weekly salesSums up last week.Only you42 runs", "weeklyEveryone1 run", "OpeningSums up last week.Store managers42 runs", "StockSums up last week.Shared by Marcus Johnson42 runs"]);
  cleanup();
  show("prompts", prompts, { text: false, sort: "updated" }, only(true, row({})));
  expect(await screen.findByRole("listitem")).toHaveTextContent("Weekly salesOnly you4 min ago");
});

it("neither offers nor shows runs where they are not recorded", async () => {
  show("prompts", prompts, {}, only(false, row({ runs: undefined })));
  expect(await screen.findByRole("listitem")).toHaveTextContent("Only you4 min ago");
  const offers = (choice: string | undefined, use_known?: boolean) => prompts.offers!("sort", choice, settingsOf("prompts"), use_known === undefined ? undefined : ({ use_known } as never));
  expect([offers("runs", false), offers("name", false), offers(undefined, false), offers("runs", true), offers("runs")]).toEqual([false, true, true, true, true]);
});

it("says what belongs in it while there is none, and leads to the part it shows", async () => {
  show("prompts", prompts, {}, only(true));
  expect(await screen.findByText("No prompts yet. Create one to use it with your assistant.")).toBeInTheDocument();
  const to = prompts.link!.to as (s: object) => string;
  expect([to({ show: "both" }), to({ show: "library" })]).toEqual(["/prompts", "/prompts?tab=library"]);
});
