import { cleanup, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { AppRow } from "@/api/applications/list";
import { signIn } from "@/test/applicationHarness";
import { applications } from "./applications";
import { asked, show } from "./testSections";

const ME = "sarah.chen@example.com";
beforeEach(() => signIn(ME, true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const row = (more: Partial<AppRow>): AppRow => ({ id: "a", name: "orders", description: "", owner_email: ME, current_release: 15, part_count: 3, environments: [{ name: "dev", release: 15 }, { name: "prod", release: 14 }], counts_state: "read", notes: [{ kind: "released" }], projects: [], updated_at: new Date().toISOString(), ...more });
const only = (items: AppRow[], reading = 0) => http.get("*/application-list", () => HttpResponse.json({ items, total: items.length, reading }));
const item = () => screen.findByRole("listitem");

it("asks for what each setting says, and for attention by the states that need a person", async () => {
  for (const [settings, query] of [
    [{}, `f.owner=${ME}&sort=-updated&per_page=5`],
    [{ show: "all", sort: "name", n: 8 }, "sort=name&per_page=8"],
    [{ show: "attention" }, "f.status=problems&f.status=blocked&f.status=failed_migration&f.status=migrations&f.status=unreleased&sort=-updated&per_page=5"],
  ] as const) {
    const sent = show("applications", applications, settings);
    await waitFor(() => expect(screen.queryByText("Loading")).toBeNull());
    expect(asked(sent, "/application-list")[0]).toBe(query);
    cleanup();
  }
});

it("says the state in the words of the Applications page, the serious ones in color", async () => {
  show("applications", applications, {}, only([
    row({ id: "a", name: "orders", notes: [{ kind: "failed_migration", version: 7, environment: "prod" }, { kind: "unreleased", count: 2 }] }),
    row({ id: "b", name: "stock", notes: [{ kind: "problems", count: 2 }] }),
    row({ id: "c", name: "bookings", notes: [{ kind: "unreleased", count: 2 }] }),
    row({ id: "d", name: "labels" }),
  ]));
  expect(await screen.findByText("Migration 7 failed in prod and 1 more")).toHaveClass("text-destructive");
  expect(screen.getByText("2 problems")).toHaveClass("text-warn");
  expect(screen.getByText(/2 unreleased parts/)).not.toHaveClass("text-warn");
  expect(screen.getByText(/Everything is released/)).toBeInTheDocument();
});

it("shows the release of each of four environments, and when it changed instead of them", async () => {
  const four = [row({ owner_email: "lisa.chang@example.com", environments: [{ name: "dev", release: 15 }, { name: "test", release: 14 }, { name: "staging", release: 14 }, { name: "prod", release: 0 }] })];
  show("applications", applications, {}, only(four));
  for (const [name, title] of [["dev", "Release 15"], ["test", "Release 14"], ["staging", "Release 14"], ["prod", "Never released"]]) expect(await screen.findByTitle(`${name}: ${title}`)).toHaveTextContent(name!);
  await waitFor(async () => expect(await item()).toHaveTextContent("· Lisa Chang"));
  cleanup();
  show("applications", applications, { releases: false }, only(four));
  expect((await item()).querySelector("time")).not.toBeNull();
  expect(await item()).not.toHaveTextContent("staging");
});

it("is there while one is still being counted, and reads again until it is", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    let reading = 1;
    const sent = show("applications", applications, {}, http.get("*/application-list", () => HttpResponse.json({ items: [row({ notes: [{ kind: reading ? "reading" : "released" }] })], total: 1, reading })));
    expect(await screen.findByText(/Reading the status/)).toBeInTheDocument();
    reading = 0;
    await vi.advanceTimersByTimeAsync(2_100);
    expect(await screen.findByText(/Everything is released/)).toBeInTheDocument();
    const read = asked(sent, "/application-list").length;
    await vi.advanceTimersByTimeAsync(10_000);
    expect(asked(sent, "/application-list")).toHaveLength(read);
  } finally {
    vi.useRealTimers();
  }
});

it("says what belongs in it while it is empty", async () => {
  show("applications", applications, {}, only([]));
  expect(await screen.findByText("You have no applications yet.")).toBeInTheDocument();
  cleanup();
  show("applications", applications, { show: "attention" }, only([]));
  expect(await screen.findByText("No application needs attention.")).toBeInTheDocument();
});
