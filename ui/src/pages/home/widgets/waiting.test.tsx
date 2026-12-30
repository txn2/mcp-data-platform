import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { WaitingResult } from "@/api/portal/hooks/waiting";
import { signIn } from "@/test/applicationHarness";
import { asked, show } from "./testSections";
import { chosenKinds, waiting } from "./waiting";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const row = (name: RegExp) => screen.findByRole("link", { name });
const answer = (body: Partial<WaitingResult>) => http.get("*/portal/waiting", () => HttpResponse.json({ data: [], total: 0, kinds: {}, unavailable: [], ...body }));
const mention = { kind: "mention" as const, id: "9", title: "Check the legend", asked_by: "lisa.chang@example.com", since: "2026-12-26T10:00:00Z", link: "", record: {} };

it("lists five things that wait, says why, and opens each where it is answered", async () => {
  const sent = show("waiting", waiting);
  const calls = await row(/Allow 5 more “addSubscribers” calls/);
  await waitFor(() => expect(calls).toHaveTextContent("Approval · Jennifer Martinez requests your approval"));
  expect(calls).toHaveAttribute("href", expect.stringMatching(/\/approvals\/apr_call_subscribers$/));
  expect(await row(/wants to edit it/)).toHaveAttribute("href", expect.stringMatching(/\/feedback\?open=access_request-ar-1#waiting$/));
  expect(screen.getAllByRole("listitem")).toHaveLength(5);
  expect(asked(sent, "/portal/waiting")).toEqual(["limit=5"]);
  fireEvent.click(await row(/^\d+ more in your Inbox$/));
  expect(window.location.pathname + window.location.hash).toMatch(/\/feedback#waiting$/);
});

it("asks for the chosen kinds alone, and counts what waits of them", async () => {
  const sent = show("waiting", waiting, { kinds: ["approval", "access_request"], n: 1 });
  expect(await screen.findAllByRole("listitem")).toHaveLength(1);
  expect(asked(sent, "/portal/waiting")).toEqual(["limit=1&kind=approval&kind=access_request"]);
});

it("counts one chosen kind by itself, and leaves out what else could not be read", async () => {
  // An answer for one kind has the numbers of all.
  show("waiting", waiting, { kinds: ["mention"], n: 1 }, answer({ data: [mention], total: 9, kinds: { mention: 3, approval: 6 }, unavailable: ["approval"] }));
  expect(await row(/^2 more in your Inbox$/)).toBeInTheDocument();
  expect(screen.queryByText(/could not be loaded/)).toBeNull();
});

it("says when some of what waits could not be read", async () => {
  show("waiting", waiting, {}, answer({ unavailable: ["feedback", "mention", "validation"] }));
  expect(await screen.findByText("Feedback, Mentions and Fixes to confirm could not be loaded. Open your Inbox to see everything.")).toBeInTheDocument();
  expect(screen.queryByText("Nothing is waiting for you.")).toBeNull();
});

it("passes over the insights a widget of an earlier release was saved with", async () => {
  expect(chosenKinds(["insight", "mention"])).toEqual(["mention"]);
  // One that had nothing else lists every kind.
  const sent = show("waiting", waiting, { kinds: ["insight"], n: 5 });
  expect(await screen.findAllByRole("listitem")).toHaveLength(5);
  expect(asked(sent, "/portal/waiting")).toEqual(["limit=5"]);
});

it("says that nothing waits", async () => {
  show("waiting", waiting, {}, answer({}));
  expect(await screen.findByText("Nothing is waiting for you.")).toBeInTheDocument();
});
