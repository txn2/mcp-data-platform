import { cleanup, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { SharedItem } from "@/api/portal/hooks/sharedItems";
import { signIn } from "@/test/applicationHarness";
import { shared } from "./shared";
import { asked, show } from "./testSections";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const item = (more: Partial<SharedItem>): SharedItem => ({ kind: "asset", id: "ast-9", name: "Staffing plan", shared_by: "lisa.chang@example.com", shared_at: new Date().toISOString(), permission: "viewer", new: false, ...more });
const answer = (items: SharedItem[]) => http.get("*/portal/shared-items", () => HttpResponse.json({ items }));
const row = (name: RegExp) => screen.findByRole("link", { name });

it("says what each item is, who shared it, and what the reader may do", async () => {
  show("shared", shared, {}, answer([
    item({ new: true }),
    item({ kind: "file", id: "res 1", name: "contacts.xlsx", permission: "editor" }),
    item({ kind: "collection", id: "col-9", name: "Board pack" }),
    item({ kind: "prompt", id: "prompt-9", name: "Write a store update", shared_by: "someone@example.org" }),
  ]));
  const plan = await row(/Staffing plan/);
  await waitFor(() => expect(plan).toHaveTextContent("Asset · Lisa Chang · you can view"));
  expect(plan).toHaveTextContent(/New/);
  expect(plan).toHaveAttribute("href", expect.stringMatching(/\/assets\/ast-9$/));
  const file = await row(/contacts\.xlsx/);
  expect(file).toHaveTextContent("File · Lisa Chang · you can edit");
  expect(file).not.toHaveTextContent(/New/);
  expect(file).toHaveAttribute("href", expect.stringMatching(/\/resources\/res%201$/));
  expect(await row(/Board pack/)).toHaveAttribute("href", expect.stringMatching(/\/collections\/col-9$/));
  expect(await row(/Write a store update/)).toHaveAttribute("href", expect.stringMatching(/\/prompts\/prompt-9$/));
  expect(await row(/Write a store update/)).toHaveTextContent("someone@example.org");
});

it("lists the newest first, and asks for what each setting says", async () => {
  const sent = show("shared", shared);
  const times = (await screen.findAllByRole("listitem")).map((li) => li.querySelector("time")!.dateTime);
  expect(times).toHaveLength(5);
  expect(times).toEqual([...times].sort().reverse());
  expect(asked(sent, "/shared-items")).toEqual(["limit=5"]);
  cleanup();
  const chosen = show("shared", shared, { kinds: ["file", "collection"], unopened: true, n: 3 });
  for (const li of await screen.findAllByRole("listitem")) expect(li).toHaveTextContent(/New/);
  expect(asked(chosen, "/shared-items")).toEqual(["kind=file&kind=collection&unopened=true&limit=3"]);
});

it("says that nothing is shared", async () => {
  show("shared", shared, {}, answer([]));
  expect(await screen.findByText("Nothing has been shared with you yet.")).toBeInTheDocument();
});
