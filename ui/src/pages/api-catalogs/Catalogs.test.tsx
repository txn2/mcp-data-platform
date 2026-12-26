import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { apiCatalogHandlers, resetApiCatalogsMock } from "@/mocks/handlers/apiCatalogs";
import { apiChangeHandlers } from "@/mocks/handlers/apiChanges";
import { catalogKnowledgeHandlers, resetCatalogKnowledgeMock } from "@/mocks/handlers/catalogKnowledge";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { CatalogRoutes } from "./CatalogRoutes";

const BASE = "/api/v1/admin/api-catalogs";
const problem = (status: number, detail: string, type = "about:blank") => HttpResponse.json({ type, status, detail }, { status });

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.removeItem("mock-persona");
  resetApiCatalogsMock();
  resetCatalogKnowledgeMock();
});

function open(rest = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...apiCatalogHandlers, ...catalogKnowledgeHandlers, ...apiChangeHandlers, ...sharedHandlers);
  renderAt(`/admin/api-catalogs${rest}`, (at) => <CatalogRoutes route={at.currentPath.replace(/[?#].*$/, "")} {...at} />);
  return sent;
}
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByRole("textbox", { name: label }), { target: { value } });
const said = () => useToastState.getState().shown;
const question = () => screen.findByRole("dialog");
async function menu(of: string, item: string | RegExp) {
  fireEvent.keyDown(await button(of), { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

describe("the list", () => {
  it("puts what needs work first and says what to do about it", async () => {
    open();
    const rows = await screen.findAllByRole("row");
    expect(rows[1]).toHaveTextContent("Invoices");
    expect(rows[1]).toHaveTextContent("Search is not ready");
    expect(rows[2]).toHaveTextContent("A change waits");
    expect(screen.getByRole("link", { name: "Weather" })).toHaveAttribute("href", expect.stringContaining("/admin/api-catalogs/weather-1"));
  });

  it("adds a catalog from an address after it was read, and takes it back", async () => {
    const sent = open();
    await press("Add an API");
    type(/Web address/, "https://api.delivery.example/openapi.yaml");
    await press(/Read the description|Next|Continue/);
    expect(await screen.findByText(/24 operations/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^Add/ }));
    await waitFor(() => expect(sent.some((r) => r.method === "POST" && r.path.endsWith("/add"))).toBe(true));
    expect(sent.find((r) => r.path.endsWith("/add"))?.body).toMatchObject({ name: "Delivery", version: "2.0", api_description: { url: "https://api.delivery.example/openapi.yaml" } });
    await waitFor(() => expect(said()?.undo).toBeTruthy());
    said()!.undo!();
    await waitFor(() => expect(sent.some((r) => r.method === "DELETE")).toBe(true));
  });

  it("says in the field that an address does not answer, and keeps what was typed", async () => {
    open();
    await press("Add an API");
    type(/Web address/, "https://gone.example/openapi.yaml");
    await press(/Read the description|Next|Continue/);
    expect(await screen.findByText("The address did not answer. Check it, or choose a file.")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /Web address/ })).toHaveValue("https://gone.example/openapi.yaml");
  });
});

describe("one catalog", () => {
  it("shows its connections, its versions and what waits", async () => {
    open("/shop-3");
    expect(await screen.findByRole("heading", { name: "Shop", level: 1 })).toBeInTheDocument();
    expect(screen.getByText("A change waits · Version 3")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "web-store" })).toHaveAttribute("href", expect.stringContaining("/admin/connections/api/web-store"));
    expect(screen.getByRole("link", { name: "Version 2" })).toBeInTheDocument();
    await press("See what changed");
    expect(await screen.findByRole("button", { name: "Use the new one…" })).toBeInTheDocument();
  });

  it("does not delete one that connections use, and offers to move them", async () => {
    const sent = open("/shop-3");
    await menu("More for this catalog", "Delete…");
    expect(await question()).toHaveTextContent(/web-store/);
    fireEvent.click(within(await question()).getByRole("button", { name: "Move the connections…" }));
    expect(await screen.findByRole("button", { name: "Move 2 connections" })).toBeInTheDocument();
    expect(await screen.findByText("3 operations of version 3 are missing there.")).toBeInTheDocument();
    expect(sent.some((r) => r.method === "DELETE")).toBe(false);
  });

  it("changes nothing of a catalog of the portal, but copies it", async () => {
    open("/platform-admin");
    await screen.findByRole("heading", { name: "Portal administration", level: 1 });
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    fireEvent.keyDown(await button("More for this catalog"), { key: "Enter" });
    expect(await screen.findByRole("menuitem", { name: "Copy to a new version…" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Delete…" })).toBeNull();
  });

  it("keeps what was typed when somebody else saved first", async () => {
    open("/shop-3", http.patch(`${BASE}/:id`, () => problem(409, "changed", "urn:mcp-data-platform:problem:changed-since")));
    await press("Edit");
    type(/Name/, "Web shop");
    await press("Save");
    expect((await screen.findAllByText(/saved/i, { selector: "[role=dialog] *" })).length).toBeGreaterThan(0);
    expect(screen.getByRole("textbox", { name: /Name/ })).toHaveValue("Web shop");
  });

  it("says when it is gone", async () => {
    open("/no-such-catalog");
    expect(await screen.findByText(/not here|deleted|does not exist/i)).toBeInTheDocument();
  });
});

describe("a change of the vendor", () => {
  const at = "/shop-3/descriptions";

  it("names what would break, and uses the new one after a question", async () => {
    const sent = open(at);
    expect(await screen.findByText("3 operations that are removed or changed are used here.")).toBeInTheDocument();
    await press("Use the new one…");
    expect(await question()).toHaveTextContent("1 removed operation is still used by the automation “nightly-revenue-sync”, and will fail there.");
    fireEvent.click(within(await question()).getByRole("button", { name: "Use the new one" }));
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/changes/change-shop-2/apply"))).toBe(true));
    await waitFor(() => expect(said()?.text).toBe("The new description is in use"));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Use the new one…" })).toBeNull());
  });

  const decide = async (name: string) => {
    await waitFor(() => expect(screen.getByRole("button", { name })).toBeEnabled());
    await press(name);
  };

  it.each([
    ["somebody else decided first", { changed_by: "lisa.chang@example.com" }, "Somebody else decided this"],
    ["a newer one came in", {}, "a newer one came in meanwhile"],
  ])("says when %s", async (_, who, text) => {
    open(at, http.post(`${BASE}/:id/specs/:spec/changes/:change/discard`, () => HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", status: 409, detail: "decided", ...who }, { status: 409 })));
    await decide("Keep the old one…");
    fireEvent.click(within(await question()).getByRole("button", { name: "Keep the old one" }));
    await waitFor(() => expect(said()?.text).toContain(text));
  });

  it("stays in the question when the decision fails", async () => {
    open(at, http.post(`${BASE}/:id/specs/:spec/changes/:change/apply`, () => problem(500, "the database is away")));
    await decide("Use the new one…");
    fireEvent.click(within(await question()).getByRole("button", { name: "Use the new one" }));
    expect(await screen.findByText("Nothing was changed: the database is away")).toBeInTheDocument();
  });

  it("compares another text with the one in use before it takes its place", async () => {
    const sent = open(at);
    await menu("More for Shop API", /Replace it/);
    type(/Web address/, "https://api.shop.example/v4.yaml");
    await press("Read the description");
    expect(await screen.findByText(/Compared with the one in use:/)).toBeInTheDocument();
    await press("Replace");
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/default/replace"))).toBe(true));
    await waitFor(() => expect(said()?.undo).toBeTruthy());
  });
});

describe("the knowledge of a vendor", () => {
  const at = "/stripe-api-2025-01/knowledge";

  it("shows an update that waits, page by page, and uses it", async () => {
    const sent = open(at);
    expect(await screen.findByText(/1 page removed, 1 page and 1 automation changed, 1 page new/)).toBeInTheDocument();
    fireEvent.click(await button("What changed"));
    await waitFor(() => expect(document.body.textContent).toContain("200 read requests"));
    await press("Use the update…");
    expect(await question()).toHaveTextContent("Pages that are removed are no longer found.");
    fireEvent.click(within(await question()).getByRole("button", { name: "Use it" }));
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/knowledge/accept?change=update-2"))).toBe(true));
    await waitFor(() => expect(said()?.text).toBe("The update is in use"));
  });

  it("hides a page and shows it again", async () => {
    const sent = open(at);
    await menu("More for Stripe limits", /Hide it/);
    await waitFor(() => expect(said()?.text).toBe("“Stripe limits” is hidden. Updates leave it hidden."));
    said()!.undo!();
    await waitFor(() => expect(sent.some((r) => r.path.endsWith("/pages/limits/restore"))).toBe(true));
  });

  it("never sends the masked address back", async () => {
    const sent = open(at);
    await press("Edit where the knowledge comes from");
    fireEvent.click(await screen.findByRole("radio", { name: /Use it at once/ }));
    await press("Save");
    await waitFor(() => expect(sent.find((r) => r.method === "PUT")?.body).toEqual({ hold: false, refresh_interval_seconds: 86400 }));
  });

  it("asks before the address is removed and says what stays", async () => {
    const sent = open(at);
    await press("Edit where the knowledge comes from");
    await press("Remove…");
    expect(await question()).toHaveTextContent("The pages stay. Hide a page if nobody should see it.");
    await press("Remove");
    await waitFor(() => expect(sent.some((r) => r.method === "DELETE" && r.path.endsWith("/knowledge"))).toBe(true));
  });

  it("says why nothing is fetched when no connection is trusted", async () => {
    open("/invoices-12/knowledge");
    expect(await screen.findByText("Nothing is fetched yet.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Look now" })).toHaveAttribute("aria-disabled", "true");
  });

  it("says why the last look failed and that the pages stay", async () => {
    open("/salesforce-rest-2025-01/knowledge");
    expect(await screen.findByText("The last look for updates failed.")).toBeInTheDocument();
    expect(screen.getByText("https://knowledge.crm.example/portal.zip answered 404 Not Found.")).toBeInTheDocument();
    fireEvent.change(screen.getByRole("textbox", { name: "Search pages" }), { target: { value: "queries 34" } });
    await waitFor(() => expect(screen.getAllByRole("button", { name: /^More for Records/ })).toHaveLength(1));
  });

  it("sets it up for a catalog that has none, and names a wrong address", async () => {
    const sent = open("/shop-3/knowledge");
    await press("Add the address");
    type(/Web address/, "http://knowledge.example.com/portal.zip");
    await press("Save");
    expect(await screen.findByText("Type a full address that starts with https://.")).toBeInTheDocument();
    type(/Web address/, "https://knowledge.example.com/portal.zip?key=abc-123");
    await press("Save");
    await waitFor(() => expect(sent.find((r) => r.method === "PUT")?.body).toMatchObject({ url: "https://knowledge.example.com/portal.zip?key=abc-123", hold: true }));
    await waitFor(() => expect(said()?.text).toBe("The address is saved. Now trust a connection."));
    expect(document.body.innerHTML).not.toContain("abc-123");
  });
});
