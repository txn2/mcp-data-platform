import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import * as download from "@/lib/download";
import { hushToast, useToastState } from "@/lib/toast";
import { mockEvents, type MockEvent } from "@/mocks/data/events";
import { signIn } from "@/test/applicationHarness";
import { ADMIN, answers, openDashboard, press, where } from "../testPage";
import { sayFile } from "./ExportSheet";

const save = vi.spyOn(download, "saveBlob").mockImplementation(() => undefined);

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  save.mockClear();
  vi.unstubAllGlobals();
});

const EVENTS = "/admin/audit/events";
const one = (test: (e: MockEvent) => boolean) => mockEvents().find(test)!;
const openEvent = (e: MockEvent) => openDashboard(`${EVENTS}?open=${e.id}`);
const page = (item: MockEvent) => answers("/audit/events/:id/page", { ...item, place: { position: 1, total: 1 } });

it("shows the newest events, and only failed ones on asking", async () => {
  openDashboard(`${EVENTS}?f.st=failed`);
  expect(await screen.findByRole("button", { name: "Remove Result: Failed" })).toBeInTheDocument();
  const { length: failed } = mockEvents().filter((e) => e.result === "failed");
  expect(await screen.findByText(new RegExp(`^${failed} of `))).toBeInTheDocument();
  expect(screen.getByText("Events are kept for 90 days.")).toBeInTheDocument();
});

it("says what one call was, and narrows the list to its session", async () => {
  const event = one((e) => e.result === "worked" && Boolean(e.session));
  openEvent(event);
  expect(await screen.findByText(/calls?, started/)).toBeInTheDocument();
  await press("button", "Show only this session");
  expect(where()).toBe(`${EVENTS}?f.sess=${event.session}`);
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("runs a call again on the page of its tool", async () => {
  const event = one((e) => e.result === "worked" && !e.gone && !e.event.arguments_not_kept);
  openEvent(event);
  await press("link", "Run again in “Try it”");
  expect(where()).toBe(`/admin/tools/${event.tool}/try?from=${event.id}`);
});

it("says why a call cannot be run again", async () => {
  openDashboard(`${EVENTS}?open=x`, page({ ...one((e) => e.result === "worked"), id: "x", gone: true }));
  expect(await screen.findByText("It cannot be run again: this tool is no longer on the platform.")).toBeInTheDocument();
});

it("tells a refused call from a failed one", async () => {
  const failed = one((e) => e.result === "failed");
  openDashboard(`${EVENTS}?open=x`, page({ ...failed, id: "x", event: { ...failed.event, error_category: "authorization_denied", error_message: "The persona does not allow it." } }));
  expect(await screen.findByText("Why it was not allowed")).toBeInTheDocument();
  expect(screen.getByText("The persona does not allow it.")).toBeInTheDocument();
});

it("leads from a call that waited to the request for approval", async () => {
  const waited = one((e) => e.result === "worked");
  openDashboard(`${EVENTS}?open=x`, page({ ...waited, id: "x", result: "waited", approval_id: "ap-1" }));
  await press("link", "See the request");
  expect(where()).toBe("/approvals/ap-1");
});

it("says that a planned run recorded a call without sending it", async () => {
  const waited = one((e) => e.result === "worked");
  openDashboard(`${EVENTS}?open=x`, page({ ...waited, id: "x", result: "waited", event: { ...waited.event, error_category: "planned" } }));
  expect(await screen.findByText("A planned run recorded this call.")).toBeInTheDocument();
});

it("says when an event is not there", async () => {
  openDashboard(`${EVENTS}?open=nothing`);
  expect(await screen.findByRole("dialog")).toHaveTextContent(/Event/);
  await waitFor(() => expect(screen.getByRole("dialog")).toHaveTextContent(/not here|not found|no longer|gone|could not/i));
});

it("saves what the list shows as a file", async () => {
  const sent = openDashboard(`${EVENTS}?f.st=failed`);
  await press("button", "Export…");
  expect(await screen.findByText(/^All events that match your search and filters, not only this page\./)).toBeInTheDocument();
  fireEvent.click(screen.getByRole("radio", { name: /^JSON/ }));
  await press("button", "Export");
  await waitFor(() => expect(save).toHaveBeenCalled());
  expect(sent.some((s) => s.path.includes("/list/export?") && s.path.includes("f.st=failed") && s.path.includes("format=json"))).toBe(true);
  expect(useToastState.getState().shown?.text).toMatch(/is saved\. It holds/);
});

it("keeps the question open when the file could not be made", async () => {
  openDashboard(EVENTS, http.get(`${ADMIN}/audit/events/list/export`, () => HttpResponse.json({ detail: "The database is busy." }, { status: 503 })));
  await press("button", "Export…");
  await press("button", "Export");
  expect(await screen.findByText("The file was not made.")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  expect(save).not.toHaveBeenCalled();
});

it("says what a file left out", () => {
  expect(sayFile({ name: "events.csv", saved: 1, matching: 1, matchingCapped: false, oldest: "" })).toBe("events.csv is saved. It holds 1 event.");
  expect(sayFile({ name: "events.csv", saved: 10_000, matching: 10_000, matchingCapped: true, oldest: "2026-12-01T10:00:00Z" })).toMatch(/^events\.csv is saved\. It holds the newest 10,000 of more than 10,000 events, back to /);
});
