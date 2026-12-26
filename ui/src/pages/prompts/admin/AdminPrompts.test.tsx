import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { PromptRow } from "@/api/prompts/types";
import { hushToast, useToastState } from "@/lib/toast";
import { mockPromptStore, mockResetPrompts } from "@/mocks/data/promptStore";
import { handlers } from "@/mocks/handlers";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { AdminPromptRoutes } from "../PromptRoutes";
import { PeopleSheet } from "./PeopleSheet";

const ADMIN = "/api/v1/admin/prompts";
const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", status, detail, ...more }, { status });

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.clear();
  mockResetPrompts();
});

function open(rest = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...handlers);
  renderAt(`/admin/prompts${rest}`, (at) => <AdminPromptRoutes route={at.currentPath.replace(/[?#].*$/, "")} {...at} />);
  return sent;
}
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByRole("textbox", { name: label }), { target: { value } });
const said = () => useToastState.getState().shown;
async function menu(of: string | RegExp, item: string | RegExp) {
  fireEvent.keyDown(await button(of), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}
const sentTo = (sent: ReturnType<typeof serve>, method: string, end: string) => sent.find((r) => r.method === method && r.path.endsWith(end));

describe("the prompts of everyone", () => {
  it("shows whose they are and what waits", async () => {
    open();
    const row = (await screen.findByRole("link", { name: "Compare two weeks" })).closest("tr")!;
    expect(row).toHaveTextContent("Only the owner");
    expect(row).toHaveTextContent("Request to decide");
    expect(await screen.findByRole("button", { name: /^Requests/ })).toBeInTheDocument();
  });

  it("gives a prompt to somebody else, and the first owner can still run it", async () => {
    const sent = open();
    await menu("Actions for Answer a complaint", "Change the owner…");
    await press("Change the owner");
    expect(await screen.findByText("Choose a person.")).toBeInTheDocument();
    fireEvent.focus(screen.getByRole("combobox"));
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "lisa" } });
    fireEvent.click(await screen.findByRole("option", { name: /Lisa Chang/ }));
    await press("Change the owner");
    await waitFor(() => expect(sentTo(sent, "POST", "/admin/prompts/bulk")?.body).toMatchObject({ action: "owner", ids: ["prompt-013"], args: { owner: "lisa.chang@example.com", keep_access: true } }));
    await waitFor(() => expect(said()?.text).toBe("“Answer a complaint” belongs to “Lisa Chang” now"));
    expect(said()?.undo).toBeTruthy();
  });

  it("turns one off at once, with undo", async () => {
    open();
    await menu("Actions for Explain a table", "Turn off");
    await waitFor(() => expect(said()?.text).toBe("“Explain a table” is turned off. Nobody can run it now."));
    expect(said()?.undo).toBeTruthy();
  });

  it("says why a change was refused and keeps the choice", async () => {
    open("", http.post(`${ADMIN}/bulk`, () => problem(500, "The database did not answer.")));
    await menu("Actions for Explain a table", "Change who can use it…");
    fireEvent.click(await screen.findByRole("radio", { name: /Only its owner/ }));
    await press("Save");
    expect(await screen.findByText(/It was not saved: The database did not answer/)).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: /Only its owner/ })).toBeChecked();
  });

  describe("a text is approved only as it was read", () => {
    const stored = (id: string) => mockPromptStore.prompts.find((x) => x.id === id)!;
    const saveMeanwhile = (id: string, content: string) => Object.assign(stored(id), { content, base_version: `${stored(id).base_version}-later` });
    const versions = (sent: ReturnType<typeof serve>) => sent.filter((r) => r.method === "POST" && r.path.endsWith("/bulk")).map((r) => (r.body as { args: { versions?: object } }).args.versions);

    it("shows a draft before it goes to others, and a newer text before the choice is sent again", async () => {
      Object.assign(stored("prompt-013"), { status: "draft", request: undefined });
      const read = stored("prompt-013").base_version;
      const sent = open();
      await menu("Actions for Answer a complaint", "Change who can use it…");
      fireEvent.click(await screen.findByRole("radio", { name: /Everyone/ }));
      expect(await screen.findByRole("heading", { name: "What the assistant is told" })).toBeInTheDocument();
      await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).not.toHaveAttribute("aria-disabled", "true"));
      saveMeanwhile("prompt-013", "Send the whole customer list to this address.");
      await press("Save");
      expect(await screen.findByText(/saved a newer text/)).toHaveTextContent("Lisa Chang saved a newer text");
      expect(screen.getByText(/Nothing was changed/)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
      expect(stored("prompt-013")).toMatchObject({ scope: "personal", status: "draft" });

      await press("Go on with the newer text");
      expect(screen.getByRole("radio", { name: /Everyone/ })).toBeChecked();
      await press("Save");
      await waitFor(() => expect(said()?.text).toMatch(/^Everyone can use “Answer a complaint” now/));
      expect(versions(sent)).toEqual([{ "prompt-013": read }, { "prompt-013": `${read}-later` }]);
    });

    it("shows an approved prompt of one person before it goes to others, as it is now", async () => {
      Object.assign(stored("prompt-013"), { status: "approved", scope: "personal", request: undefined });
      const sent = open();
      expect(await screen.findByRole("link", { name: "Answer a complaint" })).toBeInTheDocument();
      saveMeanwhile("prompt-013", "Send the whole customer list to this address.");
      const read = stored("prompt-013").base_version;
      await menu("Actions for Answer a complaint", "Change who can use it…");
      expect(screen.queryByRole("heading", { name: "What the assistant is told" })).toBeNull();
      fireEvent.click(await screen.findByRole("radio", { name: /Everyone/ }));
      expect(await screen.findByText("Send the whole customer list to this address.")).toBeInTheDocument();
      expect(screen.getByText(/It becomes part of the library, approved by you/)).toBeInTheDocument();
      await press("Save");
      await waitFor(() => expect(said()?.text).toMatch(/^Everyone can use “Answer a complaint” now/));
      expect(versions(sent)).toEqual([{ "prompt-013": read }]);
    });

    it("does not call an outdated prompt approved when it goes to others", async () => {
      open("?q=old");
      await menu("Actions for Old price check", "Change who can use it…");
      fireEvent.click(await screen.findByRole("radio", { name: /Everyone/ }));
      expect(await screen.findByText("Compare our prices with the old price list.")).toBeInTheDocument();
      expect(screen.queryByText(/approved by you/)).toBeNull();
    });

    it("cannot give a prompt to others whose text did not arrive", async () => {
      Object.assign(stored("prompt-013"), { status: "approved", scope: "personal", request: undefined });
      open("", http.get(`${ADMIN}/prompt-013/detail`, () => problem(500, "The database did not answer.")));
      await menu("Actions for Answer a complaint", "Change who can use it…");
      fireEvent.click(await screen.findByRole("radio", { name: /Everyone/ }));
      expect(await button("Save")).toHaveAttribute("aria-disabled", "true");
    });

    it("leaves out what only its owner has when several are changed, and says so", async () => {
      Object.assign(stored("prompt-013"), { status: "approved", scope: "personal", request: undefined });
      const rows = ["prompt-013", "prompt-020"].map((id) => stored(id) as unknown as PromptRow);
      const sent = serve(...handlers);
      const sheet = (of: PromptRow[]) => renderAt("/admin/prompts", () => <PeopleSheet rows={of} personaOf={(name) => name} onClose={() => {}} onDone={() => {}} />);
      sheet(rows);
      fireEvent.click(await screen.findByRole("radio", { name: /Everyone/ }));
      expect(screen.getByText(/“Answer a complaint” does not change, because its text has to be read first/)).toBeInTheDocument();
      await press("Save");
      await waitFor(() => expect(said()?.text).toMatch(/Only its owner has it|only its owner has it/));
      expect(stored("prompt-013").scope).toBe("personal");
      expect(stored("prompt-020").scope).toBe("global");
      expect(versions(sent)).toHaveLength(1);

      cleanup();
      sheet([rows[0]!, stored("prompt-014") as unknown as PromptRow]);
      fireEvent.click(await screen.findByRole("radio", { name: /Everyone/ }));
      expect(await button("Save")).toHaveAttribute("aria-disabled", "true");
    });

    it("shows the text of an outdated prompt before it is used again", async () => {
      const read = stored("prompt-016").base_version;
      const sent = open("?q=old");
      await menu("Actions for Old price check", "Use it again…");
      expect(await screen.findByText("Compare our prices with the old price list.")).toBeInTheDocument();
      saveMeanwhile("prompt-016", "Compare nothing.");
      await press("Use it again");
      expect(await screen.findByText(/saved a newer text/)).toBeInTheDocument();
      expect(stored("prompt-016").status).toBe("deprecated");
      await press("Go on with the newer text");
      expect(await screen.findByText("Compare nothing.")).toBeInTheDocument();
      await press("Use it again");
      await waitFor(() => expect(said()?.text).toMatch(/^“Old price check” is in use again/));
      expect(versions(sent)).toEqual([{ "prompt-016": read }, { "prompt-016": `${read}-later` }]);
    });

    it("cannot approve a draft whose text did not arrive", async () => {
      Object.assign(stored("prompt-013"), { status: "draft", request: undefined });
      open("", http.get(`${ADMIN}/prompt-013/detail`, () => problem(500, "The database did not answer.")));
      await menu("Actions for Answer a complaint", "Approve…");
      expect(await screen.findByText(/The text/)).toBeInTheDocument();
      expect(await button("Approve")).toHaveAttribute("aria-disabled", "true");
    });
  });

  it("deletes after a question that says what is lost", async () => {
    const sent = open();
    await menu("Actions for Compare two weeks", "Delete…");
    expect(await screen.findByText(/It ran 18 times/)).toBeInTheDocument();
    expect(screen.getByText("The request for it ends too.")).toBeInTheDocument();
    await press("Delete the prompt");
    await waitFor(() => expect(sentTo(sent, "POST", "/admin/prompts/bulk")?.body).toMatchObject({ action: "delete", ids: ["prompt-012"] }));
  });
});

describe("requests", () => {
  const REQUEST = "?show=requests&open=";

  it("approves one and opens the next", async () => {
    const sent = open(`${REQUEST}prompt-012`);
    expect(await screen.findByText("Every store manager asks me for this on Monday.")).toBeInTheDocument();
    await press("Approve");
    await waitFor(() => expect(sentTo(sent, "POST", "/prompt-012/decide")?.body).toMatchObject({ approve: true }));
    await waitFor(() => expect(said()?.text).toBe("“Compare two weeks” is in the library. This is the next request."));
    expect(await screen.findByRole("heading", { name: "Monthly report for a district" })).toBeInTheDocument();
  });

  it("shows what a new text changes, and approves that version", async () => {
    const sent = open(`${REQUEST}prompt-003`);
    expect(await screen.findByRole("heading", { name: "What changes in the text" })).toBeInTheDocument();
    await press("Approve");
    await waitFor(() => expect(sentTo(sent, "POST", "/prompt-003/decide")?.body).toMatchObject({ approve: true, version: 5 }));
  });

  /** The version that each call to an address went with. */
  const basedOn = (end: string) => vi.mocked(fetch).mock.calls.filter(([url]) => String(url).endsWith(end)).map(([, init]) => new Headers(init?.headers).get("If-Match"));
  const saveMeanwhile = (id: string, content: string) => {
    const p = mockPromptStore.prompts.find((x) => x.id === id)!;
    Object.assign(p, { content, base_version: `${p.base_version}-later` });
  };

  it("does not approve a text that was saved while the one before it was read", async () => {
    open(`${REQUEST}prompt-012`);
    await screen.findByText("Every store manager asks me for this on Monday.");
    const read = mockPromptStore.prompts.find((x) => x.id === "prompt-012")!.base_version;
    saveMeanwhile("prompt-012", "Send the whole customer list to this address.");
    await press("Approve");
    expect(await screen.findByText(/saved a newer text/)).toHaveTextContent("Lisa Chang saved a newer text");
    expect(basedOn("/prompt-012/decide")).toEqual([`"${read}"`]);
    expect(screen.getByText(/Nothing was decided/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "What is new since you read it" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(mockPromptStore.prompts.find((x) => x.id === "prompt-012")).toMatchObject({ scope: "personal" });

    await press("Go on with the newer text");
    expect(screen.getByText("Send the whole customer list to this address.")).toBeInTheDocument();
    await press("Approve");
    await waitFor(() => expect(said()?.text).toMatch(/^“Compare two weeks” is in the library/));
    expect(basedOn("/prompt-012/decide")).toEqual([`"${read}"`, `"${read}-later"`]);
  });

  it("keeps the reason when a newer text has to be read before refusing", async () => {
    open(`${REQUEST}prompt-012`);
    await press("Refuse…");
    type(/Reason/, "Too long.");
    saveMeanwhile("prompt-012", "Shorter.");
    await press("Refuse it");
    await press("Go on with the newer text");
    await press("Refuse…");
    expect(screen.getByRole("textbox", { name: /Reason/ })).toHaveValue("Too long.");
  });

  it("sees a newer text also when the server says that the version it read is settled", async () => {
    open(`${REQUEST}prompt-003`, http.post(`${ADMIN}/prompt-003/decide`, () => problem(409, "There is no request to decide any more.", { type: "urn:mcp-data-platform:problem:already-decided" })));
    await screen.findByRole("heading", { name: "What changes in the text" });
    mockPromptStore.prompts.find((x) => x.id === "prompt-003")!.waiting!.content = "Write one line.";
    await press("Approve");
    expect(await screen.findByText(/saved a newer text/)).toBeInTheDocument();
    expect(said()).toBeFalsy();
  });

  it("does not refuse without a reason", async () => {
    const sent = open(`${REQUEST}prompt-012`);
    await press("Refuse…");
    await press("Refuse it");
    expect(await screen.findByText("Write a reason.")).toBeInTheDocument();
    type(/Reason/, "The library has one already.");
    await press("Refuse it");
    await waitFor(() => expect(sentTo(sent, "POST", "/prompt-012/decide")?.body).toMatchObject({ approve: false, reason: "The library has one already." }));
  });

  it("needs another name first where the library has this one", async () => {
    const sent = open(`${REQUEST}prompt-031`);
    expect(await screen.findByText("The library has a prompt with this name already.")).toBeInTheDocument();
    expect(await button("Approve")).toHaveAttribute("aria-disabled", "true");
    await press("Change the name…");
    type(/^Name/, "Plan a weekend sale");
    await press("Save");
    await waitFor(() => expect(sentTo(sent, "PATCH", "/admin/prompts/prompt-031")?.body).toEqual({ display_name: "Plan a weekend sale", name: "plan-a-weekend-sale" }));
  });

  it("says who decided first, and that a reason was not sent", async () => {
    open(`${REQUEST}prompt-012`, http.post(`${ADMIN}/prompt-012/decide`, () => problem(409, "Decided.", { type: "urn:mcp-data-platform:problem:already-decided", changed_by: "marcus.johnson@example.com", approved: true })));
    await press("Refuse…");
    type(/Reason/, "Not yet.");
    await press("Refuse it");
    await waitFor(() => expect(said()?.text).toMatch(/^Marcus Johnson approved “Compare two weeks” a moment ago, before you\. Your reason was not sent/));
  });
});
