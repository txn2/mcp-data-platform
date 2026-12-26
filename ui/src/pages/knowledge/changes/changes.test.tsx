import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockKnowledgeChanges } from "@/mocks/data/knowledgeChanges";
import { knowledgeChangeHandlers } from "@/mocks/handlers/knowledgeChanges";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
});

const open = (address = "", ...first: HttpHandler[]) => openKnowledge(`/knowledge/changes${address}`, ...first, ...knowledgeChangeHandlers);

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));

it("lists what was changed, how, by whom, and what became of it", async () => {
  open();
  const row = await screen.findByRole("row", { name: /How gift cards work/ });
  expect(row).toHaveTextContent("Text changed");
  expect(row).toHaveTextContent("Undone");
  expect(await screen.findByRole("row", { name: /Net sales and 2 more/ })).toHaveTextContent("Current");
  fireEvent.keyDown(within(row).getByRole("button", { name: /^Actions/ }), { key: "Enter" });
  expect(await screen.findByRole("menuitem", { name: "Open the knowledge page" })).toBeInTheDocument();
  expect(screen.queryByRole("menuitem", { name: /Undo/ })).toBeNull();
});

it("shows what changed, before and after", async () => {
  open("/change-2");
  expect(await screen.findByRole("heading", { level: 1, name: "How we count a sale: text changed" })).toBeInTheDocument();
  expect(document.querySelector("del")).toHaveTextContent("ordered");
  fireEvent.click(screen.getByRole("button", { name: "Before" }));
  expect(screen.getByText(/A sale counts on the day it is ordered/)).toBeInTheDocument();
  expect(document.querySelector("del")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "After" }));
  expect(screen.getByText(/not on the day it is collected\. Gift/)).toBeInTheDocument();
});

it("shows tags as what was taken away, added and kept", async () => {
  open("/change-4");
  expect(await screen.findByText("daily")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Before" }));
  expect(screen.queryByText("stores")).toBeNull();
  expect(screen.getByText("returns")).toBeInTheDocument();
});

it("loads a long text part by part, and keeps what is shown when the rest does not come", async () => {
  let down = true;
  open("/change-11", http.get("/api/v1/portal/knowledge/changes/:id/parts", () => (down ? HttpResponse.json({ detail: "no" }, { status: 500 }) : undefined)));
  expect(await screen.findByText("5 of 34")).toBeInTheDocument();
  await press("Show 10 more");
  expect(await screen.findByText(/The rest could not be loaded/)).toBeInTheDocument();
  down = false;
  await press("Try again");
  expect(await screen.findByText("15 of 34")).toBeInTheDocument();
});

it.each([
  ["change-5", /It was changed again Dec|It was changed again .* by David Park\. Undoing this change would also undo the later one\./, "View newer change"],
  ["change-6", /The table was deleted, so this change cannot be undone\./, null],
  ["change-9", /it also created the prompt “Check a table”/, null],
  ["change-12", /it was made in the previous catalog/, null],
])("%s says why it cannot be undone", async (id, text, next) => {
  open(`/${id}`);
  expect(await screen.findByRole("heading", { name: "This change cannot be undone" })).toBeInTheDocument();
  await waitFor(() => expect(screen.getByText(text)).toBeInTheDocument());
  expect(screen.queryByRole("button", { name: "Undo this change…" })).toBeNull();
  if (next) await press(next);
  if (next) expect(await screen.findByRole("heading", { level: 1, name: /^Net sales and 2 more/ })).toBeInTheDocument();
});

it("says of a page in a project that is only read why its change cannot be undone", async () => {
  const change = { ...mockKnowledgeChanges().find((c) => c.id === "change-1")!, cannot: "read_only", block: { why: "read_only" } };
  open("/change-1", http.get("/api/v1/portal/knowledge/changes/change-1", () => HttpResponse.json(change)));
  expect(await screen.findByText(/The page belongs to a project where you have read-only access\. A project member with edit access can undo this change\./)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Undo this change…" })).toBeNull();
});

it("undoes a change with a reason, and says what that did", async () => {
  const sent = open("/change-3");
  await press("Undo this change…");
  const dialog = await screen.findByRole("dialog", { name: "Undo this change?" });
  expect(dialog).toHaveTextContent("The page is moved to Trash and can be restored. The related insight is returned to review.");
  fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "It was in the wrong place." } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Undo change" }));
  await waitFor(() => expect(useToastState.getState().shown?.text).toBe("Undone: Returns without a receipt. The insight was returned to review"));
  expect(sent.find((s) => s.path.endsWith("/undo"))?.body).toEqual({ reason: "It was in the wrong place." });
  expect(mockKnowledgeChanges().find((c) => c.id === "change-3")!.status).toBe("undone");
  expect(await screen.findByText(/The page was moved to Trash and can be restored\./)).toBeInTheDocument();
});

it("keeps the reason when the server does not undo it", async () => {
  open("/change-1", http.post("/api/v1/portal/knowledge/changes/:id/undo", () => HttpResponse.json({ detail: "Lisa Chang changed this page a minute ago." }, { status: 409 })));
  await press("Undo this change…");
  const dialog = await screen.findByRole("dialog", { name: "Undo this change?" });
  fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Wrong" } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Undo change" }));
  expect(await within(dialog).findByRole("alert")).toHaveTextContent("The change could not be undone. Lisa Chang changed this page a minute ago.");
  expect(within(dialog).getByRole("textbox")).toHaveValue("Wrong");
});

it("leads back when a change is not here, and back to the list as it was", async () => {
  open("/nope?q=sale");
  await press("Go to Changes");
  expect(window.location.pathname + window.location.search).toBe("/knowledge/changes?q=sale");
});
