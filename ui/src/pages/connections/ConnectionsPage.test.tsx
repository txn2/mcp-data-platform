import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { findMockConnection } from "@/mocks/data/connectionStore";
import { chooseIn, press, said, sentTo } from "@/test/doing";
import { open, startWithMocks } from "./testConnections";

const LIST = "/api/v1/admin/connection-instances/list";

startWithMocks();

const rowOf = async (name: string) => (await screen.findByRole("link", { name })).closest("tr, li") as HTMLElement;

describe("the list of connections", () => {
  it("shows the ones with a problem first, in words, and says how many need somebody", async () => {
    open("");
    expect(within(await rowOf("maps")).getByText("Refused the key or password")).toBeInTheDocument();
    const names = screen.getAllByRole("link").map((a) => a.textContent);
    expect(names.indexOf("maps")).toBeLessThan(names.indexOf("shop"));
    expect(screen.queryByText("http_401")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /^Need attention/ }));
    await waitFor(() => expect(window.location.search).toContain("f.attention=yes"));
    await waitFor(() => expect(screen.queryByRole("link", { name: "shop" })).toBeNull());
  });

  it("tests one, and says why it does not answer", async () => {
    open("");
    await rowOf("old-chat");
    await chooseIn("Actions for old-chat", "Test");
    await waitFor(() => expect(said()).toMatch(/^“old-chat” did not answer: /));
  });

  it("leads to what puts a state right", async () => {
    open("");
    await rowOf("chat");
    await chooseIn("Actions for chat", "Sign in…");
    expect(await screen.findByRole("tab", { name: "Sign-in", selected: true })).toBeInTheDocument();
  });

  it("names what fails before one is deleted, and asks for its name", async () => {
    const sent = open("?q=reports");
    await rowOf("reports");
    await chooseIn("Actions for reports", "Delete…");
    const asked = await screen.findByRole("dialog");
    expect(await within(asked).findByText(/Weekly sales by store/)).toBeInTheDocument();
    fireEvent.click(within(asked).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(said()).toBe("“reports” was deleted"));
    expect(sentTo(sent, "DELETE", /s3\/reports$/)).toHaveLength(1);
    expect(findMockConnection("s3", "reports")).toBeUndefined();
  });

  it("does not offer to change what the configuration file has", async () => {
    open("?q=finance");
    await rowOf("finance");
    fireEvent.keyDown(screen.getByRole("button", { name: "Actions for finance" }), { key: "Enter" });
    expect(await screen.findByRole("menuitem", { name: /^Edit/ })).toHaveAttribute("aria-disabled", "true");
    expect(screen.queryByRole("menuitem", { name: "Delete…" })).toBeNull();
  });

  it("says so when there is no database, no answer, or no sign-in state", async () => {
    const answer = (more: object) => http.get(LIST, () => HttpResponse.json({ items: [], total: 0, all: 0, page: 1, per_page: 25, filters: {}, need_attention: 0, sign_ins_known: true, has_database: true, ...more }));
    open("", answer({ has_database: false }));
    expect(await screen.findByText(/set in the configuration file of the server\. Add the first one there/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add a connection" })).toBeNull();
  });

  it("offers the first one, and the way there", async () => {
    open("", http.get(LIST, () => HttpResponse.json({ items: [], total: 0, all: 0, page: 1, per_page: 25, filters: {}, need_attention: 0, sign_ins_known: false, has_database: true })));
    expect(await screen.findByText("The state of the sign-ins could not be loaded.")).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole("button", { name: "Add a connection" })[0]!);
    expect(await screen.findByText("What do you want to connect?")).toBeInTheDocument();
  });

  it("can be tried again when it did not load", async () => {
    let answers = false;
    open("", http.get(LIST, () => (answers ? undefined : HttpResponse.json({ detail: "no" }, { status: 500 }))));
    const again = await screen.findByRole("button", { name: "Try again" });
    answers = true;
    fireEvent.click(again);
    expect(await rowOf("maps")).toBeInTheDocument();
  });

  it("tests several at once", async () => {
    const sent = open("?q=chat");
    await rowOf("chat");
    fireEvent.click(screen.getByRole("checkbox", { name: /old-chat/ }));
    await press("Test");
    await waitFor(() => expect(said()).toMatch(/1 connection did not/));
    expect(sentTo(sent, "POST", /bulk$/)[0]?.body).toEqual({ action: "test", ids: ["mcp/old-chat"] });
  });
});
