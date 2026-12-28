import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { MOCK_ME as ME } from "@/mocks/data/accessPeople";
import { signIn } from "@/test/applicationHarness";
import { recent } from "./recent";
import { asked, show } from "./testSections";

beforeEach(() => signIn(ME, false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const LISA = "lisa.chang@example.com";
const at = new Date(Date.now() - 4 * 60_000).toISOString();
const only = (...items: object[]) => http.get("*/recents", () => HttpResponse.json({ items: items.map((it, i) => ({ id: `i${i}`, name: `Item ${i}`, at, ...it })) }));

it("asks for the chosen kinds and no more than the chosen number", async () => {
  const all = ["project", "asset", "collection", "view", "page", "file", "prompt", "automation", "application", "site"].map((k) => `&kind=${k}`).join("");
  for (const [settings, query] of [[{}, `limit=8${all}`], [{ kinds: ["project"], n: 3 }, "limit=3&kind=project"]] as const) {
    const sent = show("recent", recent, { ...settings } as never);
    await screen.findAllByRole("listitem");
    expect(asked(sent, "/recents")).toEqual([query]);
    cleanup();
  }
});

it("says what each kind is known by, and when it was opened", async () => {
  show("recent", recent, {}, only(
    { kind: "asset", owner_email: ME, updated_at: at },
    { kind: "asset", owner_email: LISA },
    { kind: "project", open_items: 14, late_items: 1 },
    { kind: "project", open_items: 0 },
    { kind: "page", changed_by: "david.park@example.com" },
    { kind: "file", library: "project:p1", library_name: "Harbor Street", path: "maps", size_bytes: 57344 },
    { kind: "file", library: "shared", size_bytes: 10 },
    { kind: "collection", owner_email: ME, assets: 7 },
    { kind: "automation", owner_email: ME, last_run: "succeeded" },
    { kind: "automation", owner_email: LISA, last_run: "failed" },
    { kind: "site", address: "https://stores.example.com", owner_email: ME },
    { kind: "site", owner_email: ME },
    { kind: "view", owner_email: ME },
    { kind: "prompt", available_to: "everyone", runs: 212 },
    { kind: "prompt", available_to: "personas", personas: ["Store managers"] },
    { kind: "prompt", available_to: "owner", owner_email: ME, runs: 1 },
    { kind: "application", environment: "prod", release: 12 },
    { kind: "application", environment: "prod", release: 0, owner_email: ME },
  ));
  expect(await screen.findByText(/Asset · Lisa Chang/)).toBeInTheDocument();
  const lines = screen.getAllByRole("listitem").map((r, i) => r.textContent!.replace(`Item ${i}`, ""));
  expect(lines).toEqual([
    "Asset · Yours · changed 4 min ago", "Asset · Lisa Chang", "Project · 14 open items · 1 late", "Project · No open items", "Knowledge page · Changed by David Park",
    "File · Harbor Street › maps · 56 KB", "File · Shared with you · 10 B", "Collection · Yours · 7 assets", "Automation · Yours · last run done", "Automation · Lisa Chang · last run failed",
    "Site · stores.example.com", "Site · Yours", "View · Yours · a view of Assets", "Prompt · Everyone · 212 runs", "Prompt · Store managers", "Prompt · Yours · 1 run",
    "Application · prod is on release 12", "Application · Yours",
  ].map((line) => `${line}4 min ago`));
});

it("leads to the page of each kind", async () => {
  show("recent", recent, {}, only(...["asset", "collection", "view", "project", "page", "file", "prompt", "automation", "application", "site"].map((kind) => ({ kind, id: "a b" }))));
  const to = (await screen.findAllByRole("link")).map((a) => a.getAttribute("href")!.replace(/^\/portal/, ""));
  expect(to).toEqual(["/assets", "/collections", "/views", "/projects", "/knowledge/pages", "/resources", "/prompts", "/automations", "/applications", "/sites"].map((p) => `${p}/a%20b`));
});

it("says what belongs in it while there is none", async () => {
  show("recent", recent, {}, only());
  expect(await screen.findByText("Items you open appear here.")).toBeInTheDocument();
});
