import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockChanges, mockWriteText } from "@/mocks/data/changes";
import { changeHandlers } from "@/mocks/handlers/changes";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { ChangeLogPage } from "./ChangeLogPage";

const ENTRIES = "/api/v1/admin/config/entries/:key";
const INSTRUCTIONS = "platform/server.agent_instructions";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
});

function open(search = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...changeHandlers, ...sharedHandlers);
  renderAt(`/admin/changelog${search}`, (at) => <ChangeLogPage {...at} />);
  return sent;
}

/** The newest change of a thing, or another one of it, counted from there. */
const changeOf = (thing: string, n = 0) => mockChanges().filter((c) => c.thing === thing)[n]!;
const openOne = (id: number, ...first: HttpHandler[]) => open(`?open=${id}`, ...first);
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const said = () => useToastState.getState().shown;

it("shows who changed what, by name and in a few words", async () => {
  open();
  const row = (await screen.findAllByRole("row", { name: /^Email/ }))[0]!;
  await waitFor(() => expect(row).toHaveTextContent("Sarah Chen"));
  expect(row).toHaveTextContent("Server, Port, Password");
  expect(row).toHaveTextContent("Setting");
  expect(screen.getAllByText("Not known").length).toBeGreaterThan(0);
  expect(screen.getByText("Back to the original")).toBeInTheDocument();
  expect(screen.getByText("Deleted")).toBeInTheDocument();
});

it("asks the server for a view, and for what a row says", async () => {
  const sent = open("?view=deleted&f.act=deleted");
  expect(await screen.findByRole("heading", { name: "Deleted" })).toBeInTheDocument();
  expect(sent.some((s) => s.path.includes("/changes/list?f.act=deleted&tz="))).toBe(true);
  fireEvent.keyDown(await button("Actions for shop"), { key: "Enter" });
  expect(screen.getByRole("menuitem", { name: "Only changes of shop" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("menuitem", { name: "Only changes of this person" }));
  await waitFor(() => expect(sent.some((s) => s.path.includes("f.by="))).toBe(true));
});

it("explains the kinds in their filter", async () => {
  open();
  fireEvent.click(await button("Kind"));
  expect(await screen.findByText("Rules that every assistant reads")).toBeInTheDocument();
});

it("says that a server without a database records nothing", async () => {
  localStorage.setItem("mock-persona", "no-database");
  open();
  expect(await screen.findByText("Changes are not recorded on this server")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Views" })).toBeNull();
  expect(screen.queryByRole("searchbox")).toBeNull();
});

it("opens a change from its row, and goes to the next one", async () => {
  open();
  fireEvent.click((await screen.findAllByRole("link", { name: "Email" }))[0]!);
  const sheet = await screen.findByRole("dialog", { name: "Setting" });
  expect(await within(sheet).findByText("Password")).toBeInTheDocument();
  expect(window.location.search).toMatch(/^\?open=\d+$/);
  expect(within(sheet).getByRole("link", { name: "Open the setting" })).toHaveAttribute("href", expect.stringMatching(/\/admin\/settings\/email$/));
  fireEvent.keyDown(document.body, { key: "j" });
  expect(await screen.findByRole("dialog", { name: "Connection" })).toBeInTheDocument();
  expect(await screen.findByRole("heading", { name: "receipts-archive" })).toBeInTheDocument();
});

it("goes to where the thing is set", async () => {
  openOne(changeOf("setting/smtp").id);
  fireEvent.click(await screen.findByRole("link", { name: "Open the setting" }));
  expect(window.location.pathname).toMatch(/\/admin\/settings\/email$/);
});

it("shows what a deleted thing had, and that it is gone from its earlier changes", async () => {
  openOne(changeOf("connection/api/shop").id);
  expect(await screen.findByRole("heading", { name: "What it had" })).toBeInTheDocument();
  expect(screen.getByText("that this kind does not know")).toBeInTheDocument();
  expect(screen.queryByRole("link", { name: "Open the connection" })).toBeNull();
  cleanup();
  openOne(changeOf("connection/api/shop", 1).id);
  expect(await screen.findByText("It was deleted since.")).toBeInTheDocument();
});

it("says when nothing was changed, and when the log has no name", async () => {
  openOne(mockChanges().find((c) => c.action === "changed" && c.name === "weather")!.id);
  expect(await screen.findByText("It was saved, but nothing was changed.")).toBeInTheDocument();
  cleanup();
  openOne(mockChanges().find((c) => c.by === "")!.id);
  expect(await screen.findByText("The log has no name for this change.")).toBeInTheDocument();
});

it("compares a text with the one before, and shows each whole", async () => {
  openOne(changeOf(INSTRUCTIONS).id);
  expect(await screen.findByRole("region", { name: "What changed in the text" })).toHaveTextContent("Added: and transaction queries");
  fireEvent.click(screen.getByRole("radio", { name: "Before" }));
  expect(screen.getByRole("region", { name: "The text before" })).not.toHaveTextContent("and transaction queries");
  fireEvent.click(screen.getByRole("radio", { name: "After" }));
  expect(screen.getByRole("region", { name: "The text after" })).toHaveTextContent("and transaction queries");
});

it("says why there is no text before", async () => {
  openOne(changeOf(INSTRUCTIONS, 1).id);
  expect(await screen.findByText(/^This is the first change in the log\./)).toBeInTheDocument();
  cleanup();
  openOne(changeOf("platform/tool.trino_query.description").id);
  expect(await screen.findByText(/^Before this change the original was used\./)).toBeInTheDocument();
  cleanup();
  openOne(changeOf("platform/tool.trino_query.description", 1).id);
  expect(await screen.findByRole("region", { name: "The text that was deleted" })).toHaveTextContent("Weeks start on Monday.");
});

it("names the tools that were hidden and shown again", async () => {
  openOne(changeOf("platform/tools.deny").id);
  expect(await screen.findByRole("list", { name: "Hidden with this change" })).toHaveTextContent("graphql_export");
  fireEvent.click(await button("Show all 4 that were hidden after it"));
  expect(screen.getByRole("list", { name: "All that were hidden after it" })).toHaveTextContent("crm__delete_* every tool whose name fits");
  fireEvent.click(await button("Hide the whole list"));
  cleanup();
  openOne(changeOf("platform/tools.deny", 1).id);
  expect(await screen.findByRole("list", { name: "Shown again" })).toHaveTextContent("shop__cancel_order");
  expect(await button("Show the tool that was hidden after it")).toBeInTheDocument();
});

it("uses an earlier text again after a question, shows that change, and takes it back", async () => {
  const [now, earlier] = [changeOf(INSTRUCTIONS), changeOf(INSTRUCTIONS, 1)];
  const sent = open(`?open=${earlier.id}&f.kind=agent_instructions`);
  fireEvent.click(await button("Use this text again…"));
  const question = await screen.findByRole("dialog", { name: /^Use the text of \w+ \d+(, \d+)? again\?$/ });
  expect(within(question).getByRole("region")).toHaveTextContent("Removed: and transaction queries");
  fireEvent.click(within(question).getByRole("button", { name: "Use this text" }));
  await waitFor(() => expect(said()?.text).toMatch(/^The text of .+ is used again$/));
  const put = sent.find((s) => s.method === "PUT")!;
  expect(put.path).toContain("server.agent_instructions");
  const made = changeOf(INSTRUCTIONS);
  expect(made.id).toBeGreaterThan(now.id);
  await waitFor(() => expect(window.location.search).toContain(`open=${made.id}`));
  expect(await screen.findByText("This is the newest change. It is in use now.")).toBeInTheDocument();
  said()!.undo!();
  await waitFor(() => expect(said()?.text).toBe("Undone"));
  expect(changeOf(INSTRUCTIONS).id).toBeGreaterThan(made.id);
});

it("clears the filters when the new change would not be in them", async () => {
  open(`?open=${changeOf("platform/tools.deny", 1).id}&f.by=lisa.chang@example.com`);
  fireEvent.click(await button("Use this list again…"));
  fireEvent.click(await button("Use this list"));
  await waitFor(() => expect(window.location.search).toBe(`?open=${changeOf("platform/tools.deny").id}`));
  expect(said()?.text).toMatch(/^The list of /);
});

it("changes nothing when somebody else saved first, and asks again about what they saved", async () => {
  const DESCRIPTION = "platform/server.description";
  openOne(changeOf(DESCRIPTION, 1).id);
  fireEvent.click(await button("Use this text again…"));
  const question = await screen.findByRole("dialog", { name: /^Use the text of/ });
  mockWriteText("server.description", "kevin.wilson@example.com", "Another text.");
  const theirs = changeOf(DESCRIPTION).id;
  fireEvent.click(within(question).getByRole("button", { name: "Use this text" }));
  expect(await within(question).findByText("Nothing was changed: Kevin Wilson saved another text since you opened this.")).toBeInTheDocument();
  expect(changeOf(DESCRIPTION).id).toBe(theirs);
  expect(within(question).getByRole("region")).toHaveTextContent("Removed: Another");
  fireEvent.click(within(question).getByRole("button", { name: "Try again" }));
  await waitFor(() => expect(changeOf(DESCRIPTION).id).toBeGreaterThan(theirs));
});

it("says that nothing was changed when the connection drops or the server refuses", async () => {
  openOne(changeOf("platform/tool.trino_query.description", 2).id, http.put(ENTRIES, () => HttpResponse.json({ detail: "the text is too long" }, { status: 400 })));
  fireEvent.click(await button("Use this text again…"));
  fireEvent.click(await button("Use this text"));
  expect(await screen.findByText("Nothing was changed: the text is too long.")).toBeInTheDocument();
  fireEvent.click(await button("Keep what is used now"));
  await waitFor(() => expect(screen.queryByRole("dialog", { name: /^Use the text of/ })).toBeNull());
});
