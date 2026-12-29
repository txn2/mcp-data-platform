import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockMemoryRecords } from "@/mocks/data/memories";
import { memoryRecordHandlers } from "@/mocks/handlers/memories";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";
import { sayForgotten, sayKept } from "./words";

const PATH = "/api/v1/portal/memory/records";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
});

const open = (address = "", ...first: HttpHandler[]) => openKnowledge(`/knowledge/memory${address}`, ...first, ...memoryRecordHandlers);

const find = (id: string) => mockMemoryRecords().find((m) => m.id === id);
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const said = () => useToastState.getState().shown;

it("lists what the assistant remembers", async () => {
  open();
  const row = await screen.findByRole("row", { name: /I take the sales before the new tills/ });
  expect(row).toHaveTextContent("May be out of date");
  expect(row).toHaveTextContent("sales_2024_old");
});

it("forgets several, and undoes it", async () => {
  open("?q=note");
  (await screen.findAllByRole("checkbox", { name: /phone, note/ })).slice(0, 2).forEach((b) => fireEvent.click(b));
  await press("Forget");
  await waitFor(() => expect(said()?.text).toMatch(/^2 memories forgotten/));
  said()!.undo!();
  await waitFor(() => expect(mockMemoryRecords().filter((m) => m.status === "forgotten")).toHaveLength(2));
});

it("says why one may be out of date, and takes as up to date", async () => {
  open("/memory-5");
  expect(await screen.findByText(/is marked as Outdated\. Your assistant will not use this memory until you confirm or correct it\./)).toBeInTheDocument();
  expect(screen.getByText("Shared with your persona.")).toBeInTheDocument();
  await press("Confirm");
  await waitFor(() => expect(said()?.text).toBe("Memory confirmed"));
  expect(await screen.findByText(/when it is relevant to your question/)).toBeInTheDocument();
});

it("corrects one, and offers only the kinds that the server takes", async () => {
  const sent = open("/memory-1");
  await press("Edit");
  const dialog = await screen.findByRole("dialog", { name: "Edit memory" });
  expect(within(dialog).getAllByRole("radio")).toHaveLength(2);
  const text = within(dialog).getByRole("textbox");
  fireEvent.change(text, { target: { value: "Short" } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
  expect(await within(dialog).findByText(/Write at least 10 characters/)).toBeInTheDocument();
  fireEvent.change(text, { target: { value: "I want charts without numbers." } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
  await waitFor(() => expect(find("memory-1")!.text).toBe("I want charts without numbers."));
  expect(sent.find((s) => s.method === "PUT")?.body).toMatchObject({ kind: "personal_preference" });
});

it("keeps the text when the assistant changed it meanwhile", async () => {
  open("/memory-2", http.put(`${PATH}/:id`, () => HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", detail: "changed" }, { status: 409 })));
  await press("Edit");
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Answer in one sentence." } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
  expect(await within(dialog).findByRole("alert")).toHaveTextContent("Your assistant changed this memory in the meantime.");
  expect(within(dialog).getByRole("textbox")).toHaveValue("Answer in one sentence.");
});

it("names the administrator who saved first", async () => {
  open("/memory-2", http.put(`${PATH}/:id`, () => HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", detail: "changed", changed_by: "dana@example.com" }, { status: 409 })));
  await press("Edit");
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Answer in one sentence." } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
  const alert = await within(dialog).findByRole("alert");
  await waitFor(() => expect(alert).toHaveTextContent(/dana.* changed this memory in the meantime/i));
  expect(alert).not.toHaveTextContent("Your assistant");
});

it("says which administrator changed one, and when", async () => {
  open("/memory-2", http.get(`${PATH}/:id`, () => HttpResponse.json({ ...find("memory-2"), changed: { by: "dana@example.com", at: "2026-12-03T22:02:00Z" } })));
  const line = await screen.findByText(/^Changed by an administrator/);
  await waitFor(() => expect(line).toHaveTextContent(/^Changed by an administrator, .*dana.*, on December 3, .*\.$/i));
});

it("says nothing of an administrator when none changed it", async () => {
  open("/memory-1");
  await button("Edit");
  expect(screen.queryByText(/administrator, /)).toBeNull();
});

it("forgets, remembers again, and deletes for good only after asking", async () => {
  open("/memory-3");
  await press("Forget");
  expect(await screen.findByText(/It will be deleted in 90 days/)).toBeInTheDocument();
  await press("Restore");
  await press("Forget");
  await press("Delete permanently…");
  const dialog = await screen.findByRole("dialog", { name: "Delete this memory permanently?" });
  expect(dialog).toHaveTextContent("This cannot be undone.");
  fireEvent.click(within(dialog).getByRole("button", { name: "Delete permanently" }));
  await waitFor(() => expect(find("memory-3")).toBeUndefined());
  await waitFor(() => expect(window.location.pathname).toBe("/knowledge/memory"));
});

it.each([
  ["insight-7", "It is waiting for review. Edit it on the insight page."],
  ["insight-10", /edit the page or table it was added to/],
  ["insight-12", /A reviewer declined it/],
])("%s says that it is also an insight", async (id, text) => {
  open(`/${id}`);
  expect(await screen.findByText(text)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
  await press("Open insight");
  expect(window.location.pathname).toBe(`/knowledge/insights/${id}`);
});

it("names what replaced one", async () => {
  open("/memory-11");
  expect(await screen.findByRole("link", { name: /in the East and in the North/ })).toBeInTheDocument();
});

it("says when it is not here", async () => {
  open("/nope");
  expect(await screen.findByText("This memory was deleted or belongs to someone else.")).toBeInTheDocument();
});

it("says what forgetting does to its insight, and how long it is kept", () => {
  expect(sayForgotten({ insight: "waiting" })).toContain("removed from review");
  expect(sayForgotten({ insight: "applied" })).toContain("Memory forgotten. Its insight is no longer visible to others");
  expect(sayForgotten({})).toBe("Memory forgotten");
  expect(sayKept(undefined)).toBe("It is kept in this list until you delete it.");
  expect(sayKept(new Date(Date.UTC(2026, 11, 25)).toISOString(), Date.UTC(2026, 11, 24))).toContain("in 1 day, on");
});
