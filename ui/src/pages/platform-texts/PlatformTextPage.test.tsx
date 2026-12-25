import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, type HttpHandler } from "msw";
import { useState } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { TextName } from "@/api/admin/hooks/texts";
import { keepDraft, readDraft } from "@/lib/drafts";
import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { hushToast, useToastState } from "@/lib/toast";
import { mockNewestText, mockWriteText } from "@/mocks/data/changes";
import { problem } from "@/mocks/handlers/answers";
import { changeHandlers } from "@/mocks/handlers/changes";
import { textHandlers } from "@/mocks/handlers/texts";
import { signIn } from "@/test/applicationHarness";
import { renderWithQuery, serve } from "@/test/serve";
import { PlatformTextPage } from "./PlatformTextPage";

const ADMIN = "/api/v1/admin";
const KEYS = { description: "server.description", instructions: "server.agent_instructions" };

// The editor itself has tests of its own, and jsdom cannot lay it out.
vi.mock("@/components/MarkdownEditor", () => ({
  MarkdownEditor: ({ label, value, onChange, placeholder }: { label: string; value: string; onChange: (v: string) => void; placeholder: string }) => <textarea aria-label={label} placeholder={placeholder} value={value} onChange={(e) => onChange(e.target.value)} />,
}));

let went = "";
function Shown({ name }: { name: TextName }) {
  const [path, setPath] = useState("");
  went = path;
  return <PlatformTextPage name={name} onNavigate={setPath} />;
}

beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  mockWriteText(KEYS.description, "sarah.chen@example.com", "Sales and stores.");
  mockWriteText(KEYS.instructions, "sarah.chen@example.com", "Weeks start on Monday.");
});
afterEach(() => {
  cleanup();
  hushToast();
  localStorage.clear();
});

function open(name: TextName, ...first: HttpHandler[]) {
  const sent = serve(...first, ...textHandlers, ...changeHandlers);
  renderWithQuery(<Shown name={name} />);
  return sent;
}
const press = async (name: string | RegExp, role = "button") => fireEvent.click(await screen.findByRole(role, { name }));
const field = async (label = "Description") => (await screen.findByLabelText(label)) as HTMLTextAreaElement;
const write = async (value: string, label?: string) => fireEvent.change(await field(label), { target: { value } });
const toast = () => useToastState.getState().shown;
const stored = (name: TextName) => mockNewestText(KEYS[name])?.text;

it("shows the text, who changed it and what assistants get", async () => {
  open("description");
  expect(await field()).toHaveValue("Sales and stores.");
  expect(screen.getByRole("heading", { level: 1, name: "Description" })).toBeInTheDocument();
  expect(screen.getByText(/^Changed by|^Changed$/)).toHaveTextContent(/^Changed by .*just now|^Changed by/);
  await press("Finance Executive", "link");
  expect(went).toBe("/admin/personas/finance-executive");
  await press("See the whole text");
  const sheet = within(await screen.findByRole("dialog", { name: "What assistants get" }));
  expect(sheet.getByText("ACME Data Platform")).toBeInTheDocument();
  expect(await sheet.findByText("Sales and stores.")).toBeInTheDocument();
});

it("saves, says so, and brings the text before back", async () => {
  let based: string | null = null;
  const version = String(mockNewestText(KEYS.description)!.id);
  const sent = open("description", http.put(`${ADMIN}/config/entries/:key`, ({ request }) => {
    based ??= request.headers.get("If-Match");
  }));
  expect(await screen.findByRole("button", { name: "Save" })).toBeDisabled();
  await write("Sales, stores and returns.");
  expect(screen.getByText("Not saved yet")).toBeInTheDocument();
  expect(hasUnsavedChanges()).toBe(true);
  await press("Save");
  await waitFor(() => expect(toast()?.text).toBe("Saved. Assistants read it in their next conversation."));
  const put = sent.find((r) => r.method === "PUT")!;
  expect(put.body).toEqual({ value: "Sales, stores and returns." });
  expect(based).toContain(version);
  await waitFor(() => expect(hasUnsavedChanges()).toBe(false));
  toast()!.undo!();
  await waitFor(() => expect(stored("description")).toBe("Sales and stores."));
  await waitFor(async () => expect(await field()).toHaveValue("Sales and stores."));
});

it("keeps what is typed while a save is under way as not saved", async () => {
  open("description");
  await write("One");
  await press("Save");
  await write("One and two");
  await waitFor(() => expect(stored("description")).toBe("One"));
  await waitFor(() => expect(toast()).not.toBeNull());
  expect(await field()).toHaveValue("One and two");
  await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
  expect(screen.getByText("Not saved yet")).toBeInTheDocument();
});

it("keeps the text when it could not be saved", async () => {
  open("description", http.put(`${ADMIN}/config/entries/:key`, () => problem(500, "The database did not answer."), { once: true }));
  await write("New");
  await press("Save");
  expect(await screen.findByRole("alert")).toHaveTextContent("It was not saved.The database did not answer. Your text is still here.");
  expect(await field()).toHaveValue("New");
  await press("Try again");
  await waitFor(() => expect(stored("description")).toBe("New"));
});

async function clash() {
  await write("Mine");
  mockWriteText(KEYS.description, "marcus.johnson@example.com", "Theirs");
  await press("Save");
  await screen.findByText(/saved this text while you were writing/);
}

it("asks whose text goes on when somebody else saved first", async () => {
  open("description");
  await clash();
  expect(stored("description")).toBe("Theirs");
  await press("Show the difference");
  expect(screen.getByLabelText("From theirs to yours")).toBeInTheDocument();
  await press("Save mine");
  await waitFor(() => expect(stored("description")).toBe("Mine"));
  await waitFor(() => expect(screen.queryByText(/saved this text while/)).toBeNull());
});

it("takes the text of the other one, with a way back", async () => {
  open("description");
  await clash();
  await press("Take theirs");
  expect(await field()).toHaveValue("Theirs");
  expect(screen.queryByText(/saved this text while/)).toBeNull();
  toast()!.undo!();
  await waitFor(async () => expect(await field()).toHaveValue("Mine"));
});

it("asks before it discards, and brings it back", async () => {
  open("description");
  await write("Half");
  await press("Discard changes");
  await press("Keep writing");
  expect(await field()).toHaveValue("Half");
  await press("Discard changes");
  fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Discard changes" }));
  expect(await field()).toHaveValue("Sales and stores.");
  toast()!.undo!();
  await waitFor(async () => expect(await field()).toHaveValue("Half"));
});

it("goes back to the original after a question that shows it", async () => {
  const sent = open("description");
  await press("Compare with the original");
  expect(screen.getByLabelText("From the original to the text on the page")).toBeInTheDocument();
  await press("Use the original…");
  expect(within(await screen.findByRole("dialog", { name: "Use the original text again?" })).getByText("The data platform of ACME Corp.")).toBeInTheDocument();
  await press("Use the original");
  await waitFor(async () => expect(await field()).toHaveValue("The data platform of ACME Corp."));
  expect(sent.some((r) => r.method === "DELETE")).toBe(true);
  expect(await screen.findByText(/^This is the original text/)).toBeInTheDocument();
  await waitFor(() => expect(toast()).not.toBeNull());
  toast()!.undo!();
  await waitFor(() => expect(stored("description")).toBe("Sales and stores."));
});

it("deletes the text where there is no original", async () => {
  open("instructions");
  await press("Delete the text…");
  await press("Delete the text");
  await waitFor(async () => expect(await field("Instructions")).toHaveValue(""));
  expect(await screen.findByText("Nothing is written yet.")).toBeInTheDocument();
});

it("reads an earlier version, compares it and puts it into the field", async () => {
  open("description");
  expect(await screen.findByRole("button", { name: /^Show all/ })).toBeInTheDocument();
  await press(/^Show all/);
  await press("Read the version from the server’s configuration file");
  expect(await screen.findByRole("dialog", { name: "The original" })).toHaveTextContent("The data platform of ACME Corp.");
  await press("Close", "button").catch(() => fireEvent.keyDown(document.activeElement!, { key: "Escape" }));
  fireEvent.click((await screen.findAllByRole("button", { name: /^Read the version of/ })).pop()!);
  await press("Compare with the text on the page");
  expect(await screen.findByLabelText("From this version to the text on the page")).toBeInTheDocument();
  await press("Put it into the field");
  expect(toast()?.text).toBe("The earlier text is in the field. Press “Save” to use it.");
  expect(await field()).toHaveValue("Sales of all stores.");
  expect(screen.getByText("Not saved yet")).toBeInTheDocument();
});

it("says that a version could not be read", async () => {
  open("description", http.get(`${ADMIN}/config/changes/:id`, () => problem(500, "no")));
  fireEvent.click((await screen.findAllByRole("button", { name: /^Read the version of/ }))[0]!);
  expect(await screen.findByText(/^This version could not be loaded/)).toBeInTheDocument();
});

it("names tools that do not exist, before and after saving", async () => {
  mockWriteText(KEYS.instructions, "sarah.chen@example.com", "Use trino_foo.");
  open("instructions");
  expect(await screen.findByText("A tool in this text does not exist")).toBeInTheDocument();
  await write("Use trino_explain and trino_foo.", "Instructions");
  expect(await screen.findByText("Some tools in this text do not exist")).toBeInTheDocument();
  expect(screen.getByText(/does not exist any more/)).toHaveTextContent("trino_explain does not exist any more. Use trino_query.");
});

it("says that a text is long, and does not save one that is too long", async () => {
  const sent = open("instructions");
  await write("word ".repeat(2001), "Instructions");
  expect(screen.getByText("This is long: 2,001 words.")).toBeInTheDocument();
  await write("é".repeat(17 * 1024), "Instructions");
  expect(screen.getByRole("alert")).toHaveTextContent("Take out 2 KB.This is 34 KB, and 32 KB is the most.");
  expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  expect(sent.some((r) => r.method === "PUT")).toBe(false);
});

it("lists what the platform says already", async () => {
  open("instructions");
  await press("What the platform says already");
  expect(screen.getByText(/^Search first\./)).toBeInTheDocument();
  await press("See the whole text");
  expect(within(await screen.findByRole("dialog")).getByText(/^Discover before you act\./)).toBeInTheDocument();
});

it("says that the rules of the platform could not be read", async () => {
  const { rules: _none, ...without } = { rules: [], key: KEYS.instructions, value: "", origin: "none", original: "", editable: true, version: "0", platform: "ACME", personas: [], unknown_tools: [] };
  open("instructions", http.get(`${ADMIN}/texts/instructions`, () => new Response(JSON.stringify(without), { headers: { "Content-Type": "application/json" } })));
  await press("What the platform says already");
  expect(screen.getByText(/^The platform’s own rules could not be loaded/)).toBeInTheDocument();
  expect(screen.queryByText("Personas with a text of their own")).toBeNull();
});

it("offers what was written here before and not saved", async () => {
  keepDraft("platform-text:description", "From yesterday");
  open("description");
  await press("Go on with it");
  expect(await field()).toHaveValue("From yesterday");
  cleanup();
  open("description");
  await press("Leave it out");
  expect(readDraft("platform-text:description")).toBeNull();
});

it("only shows a text that is set in the server’s file", async () => {
  localStorage.setItem("mock-persona", "no-database");
  open("description");
  expect(await screen.findByText(/It cannot be changed here/)).toBeInTheDocument();
  expect(screen.getByText("The data platform of ACME Corp.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
  expect(screen.queryByText("What to write")).toBeNull();
});

it("says that the text could not be loaded, and tries again", async () => {
  open("description", http.get(`${ADMIN}/texts/description`, () => problem(500, "no"), { once: true }));
  await press("Try again");
  expect(await field()).toHaveValue("Sales and stores.");
});

it("opens the other text and the changes of this one", async () => {
  open("description");
  await press("Open Agent instructions", "link");
  expect(went).toBe("/admin/agent-instructions");
  await press("Open the Change log", "link");
  expect(went).toBe("/admin/changelog?f.kind=description");
});
