import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockPromptStore, mockResetPrompts } from "@/mocks/data/promptStore";
import { handlers } from "@/mocks/handlers";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { PromptRoutes } from "./PromptRoutes";

const PORTAL = "/api/v1/portal/prompts";
const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", status, detail, ...more }, { status });

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.clear();
  mockResetPrompts();
});

function open(address: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...handlers);
  renderAt(address, (at) => <PromptRoutes route={at.currentPath.replace(/[?#].*$/, "")} {...at} />);
  return sent;
}
const heading = (name: string | RegExp) => screen.findByRole("heading", { name, level: 1 });
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByRole("textbox", { name: label }), { target: { value } });
const said = () => useToastState.getState().shown;
const here = () => window.location.pathname.replace(/^\/portal/, "") + window.location.search;
const dialog = () => screen.findByRole("dialog");
async function menu(of: string | RegExp, item: string | RegExp) {
  fireEvent.keyDown(await button(of), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}
const sentTo = (sent: ReturnType<typeof serve>, method: string, end: string) => sent.find((r) => r.method === method && r.path.endsWith(end));

describe("the list", () => {
  it("shows my own prompts first, with how many each part has", async () => {
    open("/prompts");
    expect(await screen.findByRole("link", { name: "Weekly sales summary" })).toHaveAttribute("href", expect.stringContaining("/prompts/prompt-010"));
    expect(screen.queryByRole("link", { name: "Explain a table" })).not.toBeInTheDocument();
    expect(await screen.findByRole("tab", { name: /^Library ?\d+/ })).toBeInTheDocument();
  });

  it("moves a prompt to a collection, and can take it back", async () => {
    const sent = open("/prompts");
    await menu("Actions for Answer a complaint", /collection/);
    await dialog();
    fireEvent.click(screen.getByRole("radio", { name: "Into a collection" }));
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "Stores" } });
    fireEvent.click(await screen.findByRole("option", { name: /Stores/ }));
    await press("Move");
    await waitFor(() => expect(sentTo(sent, "POST", "/prompts/bulk")?.body).toMatchObject({ action: "collection", ids: ["prompt-013"], args: { collection_id: "pcol-002" } }));
    await waitFor(() => expect(said()?.undo).toBeTruthy());
  });

  it("says that the list did not load, and offers to try again", async () => {
    open("/prompts", http.get(`${PORTAL}/list`, () => problem(500, "Not now.")));
    expect(await screen.findByText("Prompts could not be loaded", undefined, { timeout: 8000 })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});

describe("one prompt", () => {
  it("makes the sentence for the chat from what is filled in", async () => {
    open("/prompts/prompt-010");
    await heading("Weekly sales summary");
    fireEvent.change(await screen.findByRole("textbox", { name: /week_ending/ }), { target: { value: "January 3" } });
    expect(screen.getByText(/January 3/)).toBeInTheDocument();
    expect(screen.getByText(/Your assistant asks for what is still in/)).toBeInTheDocument();
  });

  it("offers it to others, and takes the request back", async () => {
    const sent = open("/prompts/prompt-010");
    await menu(/^More for/, "Offer it to others…");
    await dialog();
    type(/Message/, "Tested with four stores.");
    await press("Send the request");
    await waitFor(() => expect(sentTo(sent, "POST", "/prompt-010/offer")?.body).toEqual({ scope: "global", personas: [], message: "Tested with four stores." }));
    await waitFor(() => expect(said()?.undo).toBeTruthy());
    said()!.undo!();
    await waitFor(() => expect(sentTo(sent, "DELETE", "/prompt-010/offer")).toBeTruthy());
  });

  it("shows why a request was refused", async () => {
    open("/prompts/prompt-011");
    expect(await screen.findByText(/Name the table it reads, then ask again\./)).toBeInTheDocument();
  });

  it("asks before it deletes, and goes back to the list", async () => {
    const sent = open("/prompts/prompt-013");
    await menu(/^More for/, "Delete…");
    expect(await dialog()).toHaveTextContent("Answer a complaint");
    fireEvent.click(within(await dialog()).getByRole("button", { name: /^Delete/ }));
    await waitFor(() => expect(here()).toBe("/prompts"));
    expect(sentTo(sent, "DELETE", "/prompt-013")).toBeTruthy();
  });

  it("offers to ask for a prompt that is closed", async () => {
    open("/prompts/prompt-closed");
    expect(await screen.findByRole("button", { name: /Ask for access/ })).toBeInTheDocument();
  });

  it("keeps the page when only its files do not load", async () => {
    open("/prompts/prompt-010", http.get(`${PORTAL}/prompt-010/attachments`, () => problem(400, "No storage.")));
    await button("Copy the sentence");
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy the sentence" })).toBeInTheDocument();
  });
});

describe("the files of a prompt", () => {
  const files = () => mockPromptStore.prompts.find((p) => p.id === "prompt-010")!.files;

  it("keeps a file that somebody attached before a detached one is put back", async () => {
    mockPromptStore.prompts.find((p) => p.id === "prompt-010")!.files = ["res-001", "res-008"];
    open("/prompts/prompt-010");
    const [first] = await screen.findAllByRole("button", { name: /^More for (?!this prompt)/ });
    fireEvent.keyDown(first!, { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: "Detach" }));
    await waitFor(() => expect(said()?.undo).toBeTruthy());
    expect(files()).toEqual(["res-008"]);
    mockPromptStore.prompts.find((p) => p.id === "prompt-010")!.files.push("res-015");
    said()!.undo!();
    await waitFor(() => expect(files()).toEqual(["res-001", "res-008", "res-015"]));
  });

  it("counts the automations that the reader cannot open", async () => {
    Object.assign(mockPromptStore.prompts.find((p) => p.id === "prompt-010")!, { hidden_automations: 2 });
    open("/prompts/prompt-010");
    expect(await screen.findByText("2 automations that you cannot open")).toBeInTheDocument();
  });
});

describe("writing one", () => {
  it("finds the values in the text and asks what to give for each", async () => {
    open("/prompts/prompt-013/edit");
    const values = await screen.findByRole("list", { name: "Values it asks for" });
    expect(within(values).getByRole("group", { name: "complaint" })).toBeInTheDocument();
    expect(within(values).getByRole("textbox", { name: "What to give" })).toHaveValue("Paste the message of the customer");
  });

  it("sends only what changed", async () => {
    const sent = open("/prompts/prompt-013/edit");
    await heading(/Answer a complaint/);
    type(/^Name/, "Answer a kind complaint");
    await press("Save");
    await waitFor(() => expect(here()).toBe("/prompts/prompt-013"));
    expect(sentTo(sent, "PATCH", "/prompt-013")?.body).toMatchObject({ display_name: "Answer a kind complaint" });
    expect(sentTo(sent, "PATCH", "/prompt-013")?.body).not.toHaveProperty("content");
  });

  it("keeps everything when saving fails", async () => {
    open("/prompts/prompt-013/edit", http.patch(`${PORTAL}/prompt-013`, () => problem(500, "The database did not answer.")));
    await heading(/Answer a complaint/);
    type(/^Name/, "Answer a kind complaint");
    await press("Save");
    expect(await screen.findByText(/Everything you wrote is still here/)).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /^Name/ })).toHaveValue("Answer a kind complaint");
  });

  it("says in the field what is missing, and sends nothing", async () => {
    const sent = open("/prompts/new");
    await press("Create the prompt");
    await waitFor(() => expect(screen.getByRole("textbox", { name: /^Name/ })).toBeInvalid());
    expect(sent.some((r) => r.method === "POST" && r.path.endsWith("/create"))).toBe(false);
  });
});
