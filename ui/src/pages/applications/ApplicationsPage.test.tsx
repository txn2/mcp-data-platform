import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { findApp, mockApps } from "@/mocks/data/apps";
import { act, at, begin, button, end, menu, open, pick, press, type } from "./testPage";

beforeEach(() => begin());
afterEach(end);

const LIST = "/applications";
const row = async (name: string) => (await screen.findByRole("link", { name })).closest("tr")!;
const search = (q: string) => `${LIST}?q=${q}`;

describe("the list", () => {
  it("says what is wrong with an application, and how old the counts are", async () => {
    findApp("app-loyalty")!.counted = new Date(Date.now() - 3 * 3_600_000).toISOString();
    open(search("loyalty"));
    const loyalty = await row("loyalty-cards");
    expect(loyalty).toHaveTextContent("1 problem stops a release");
    expect(loyalty).toHaveTextContent("Checked 3 hours ago");
  });

  it("does not wait for a status that is still being read, and says when one cannot be read", async () => {
    open(search("store-finder"));
    expect(await row("store-finder")).toHaveTextContent("Reading the status");
    end();
    begin();
    open(search("price-labels"));
    expect(await row("price-labels")).toHaveTextContent("Status not available");
    await menu("Actions for price-labels", "Load the status again");
  });

  it("asks again while a status is being read, and stops then", async () => {
    const app = findApp("app-finder")!;
    const sent = open(search("store-finder"));
    await row("store-finder");
    app.counts = "read";
    await waitFor(async () => expect(await row("store-finder")).not.toHaveTextContent("Reading the status"), { timeout: 9000 });
    expect(sent.filter((s) => s.path.includes("/application-list")).length).toBeGreaterThan(1);
  });

  it("shows only what needs attention, in its address too", async () => {
    open(LIST);
    fireEvent.click(await screen.findByRole("button", { name: /^Needs attention \d+$/ }));
    await waitFor(() => expect(at()).toBe(`${LIST}?f.attention=yes`));
    expect(await row("loyalty-cards")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "returns-desk" })).toBeNull();
  });

  it("lists the other things to know about an application behind a number", async () => {
    open(search("loyalty"));
    const loyalty = await row("loyalty-cards");
    const more = within(loyalty).getByRole("button", { name: /^\d more for loyalty-cards$/ });
    fireEvent.keyDown(more, { key: "Enter" });
    expect((await screen.findAllByRole("menuitem")).length).toBe(Number(more.textContent!.replace("+", "")));
  });

  it("says that a filter of an older link is not there any more", async () => {
    open(`${LIST}?old=region`);
    expect(await screen.findByText(/^This link included a filter by “.*” that no longer exists\.$/)).toBeInTheDocument();
    await press("Close");
    expect(at()).toBe(LIST);
  });

  it("puts an application under each of its projects", async () => {
    open(`${LIST}?group=project&q=warehouse`);
    await screen.findAllByRole("link", { name: "warehouse" });
    expect(screen.getAllByRole("link", { name: "warehouse" })).toHaveLength(2);
    expect(screen.getByText("Store openings")).toBeInTheDocument();
    expect(screen.getByText("Weekly reporting")).toBeInTheDocument();
  });

  it("says what failed and loads again", async () => {
    let down = true;
    open(LIST, http.get("*/api/v1/portal/application-list", () => (down ? HttpResponse.json({ detail: "down" }, { status: 503 }) : undefined)));
    const again = await screen.findByRole("button", { name: "Try again" }, { timeout: 9000 });
    down = false;
    fireEvent.click(again);
    expect(await row("shop")).toBeInTheDocument();
  });

  it("offers the import to administrators only", async () => {
    begin("lee.park@example.com", false);
    open(LIST);
    await row("shop");
    expect(await button("New application")).toBeInTheDocument();
    await menu("More actions for this list");
    await screen.findAllByRole("menuitem");
    expect(screen.queryByRole("menuitem", { name: /^Import/ })).toBeNull();
  });
});

describe("a new application", () => {
  it("is made with a free name, its environments in order, and a schema of its own", async () => {
    const sent = open(LIST);
    await press("New application");
    await screen.findByRole("dialog", { name: "New application" });
    type(/^Name(?!,)/, "warehouse");
    expect((await screen.findAllByText(/An application with this name exists/, undefined, { timeout: 4000 })).length).toBeGreaterThan(0);
    type(/^Name(?!,)/, "Gift Cards");
    expect(screen.getByLabelText(/^Name(?!,)/)).toHaveValue("gift-cards");
    expect(await screen.findByText(/The name will be gift-cards\. This name is available\./, undefined, { timeout: 4000 })).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole("radiogroup", { name: /own database tables/ })).getByRole("radio", { name: /^Yes/ }));
    await pick(/^Database/, /acme-shop/);
    await act("Create application");
    await waitFor(() => expect(findApp("gift-cards")).toBeDefined());
    expect(sent.find((s) => s.method === "POST" && s.path.endsWith("/applications"))?.body).toMatchObject({ name: "gift-cards", connection: "acme-shop", environments: ["dev", "prod"] });
    expect(await screen.findByRole("heading", { level: 1, name: "gift-cards" })).toBeInTheDocument();
  });
});

describe("an import", () => {
  const BUNDLE = { format: "mcp-data-platform.application", format_version: 2, application: { name: "shop-copy", description: "Takes orders" }, release: 4, scripts: [{ name: "orders-api" }, { name: "nightly-report" }], names: { connections: ["other-warehouse"] } };
  const choose = async (content: unknown) => {
    await menu("More actions for this list", /^Import an application/);
    const window = await screen.findByRole("dialog");
    const file = new File([typeof content === "string" ? content : JSON.stringify(content)], "shop.json", { type: "application/json" });
    fireEvent.change(window.querySelector('input[type="file"]')!, { target: { files: [file] } });
  };

  it("wants each name of the other portal matched before it starts", async () => {
    open(LIST, http.get("*/api/v1/portal/project-connections", () => HttpResponse.json({ connections: [{ name: "acme-warehouse" }] })));
    await row("shop");
    await choose(BUNDLE);
    expect(await screen.findByText(/No connection here has this name\./)).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toHaveTextContent(/still needs? a match/);
    await act("Import application");
    expect(await screen.findByText("Select a connection.")).toBeInTheDocument();
    expect(findApp("shop-copy")).toBeUndefined();
    await pick(/^other-warehouse/, /acme-warehouse/);
    await act("Import application");
    expect(await screen.findByText("“shop-copy” is imported", undefined, { timeout: 9000 })).toBeInTheDocument();
    expect(mockApps().some((a) => a.application.name === "shop-copy")).toBe(true);
  });

  it("says which forms wait for an approval, before it and after it", async () => {
    open(LIST);
    await row("shop");
    const form = { name: "gift-request", source: "def form_spec(req):\n    return {}\n\ndef form_submit(req, values):\n    return None\n", handlers: { endpoints: [{ name: "gifts", auth_mode: "public" }, { name: "gifts-staff", auth_mode: "authenticated" }] } };
    const api = { name: "orders-api", source: "def handle(req):\n    return {}\n", handlers: { endpoints: [{ name: "orders", auth_mode: "public" }] } };
    await choose({ ...BUNDLE, scripts: [form, api], names: {} });
    expect(await screen.findByText("1 form will wait for an approval.")).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toHaveTextContent(/approved version 1: \/forms\/gifts$|approved version 1: \/forms\/gifts(?!-)/);
    expect(screen.getByRole("dialog")).not.toHaveTextContent("/forms/orders");
    await act("Import application");
    expect(await screen.findByText("1 form waits for the approval of an administrator:", undefined, { timeout: 9000 })).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toHaveTextContent("version 1, at /forms/gifts. Only people who are signed in can open it until then.");
    expect(screen.getByRole("link", { name: "gifts" })).toHaveAttribute("href", expect.stringContaining("/automations/au-hours/handlers"));
  });

  it("says why a file cannot be used", async () => {
    open(LIST);
    await row("shop");
    await choose({ ...BUNDLE, format_version: 99 });
    expect((await screen.findAllByText(/newer version/i)).length).toBeGreaterThan(0);
    expect(within(screen.getByRole("dialog")).getByRole("button", { name: "Import application" })).toHaveAttribute("aria-disabled", "true");
  });
});

describe("the web addresses", () => {
  it("say what an address waits for, and since when", async () => {
    const since = new Date(Date.now() - 5 * 60_000).toISOString();
    open("/applications/app-loyalty/overview", http.get("*/api/v1/portal/application-addresses/loyalty-cards", () => HttpResponse.json({
      page_origin: "https://loyalty-cards.pages.example.net", domains: [], page_origin_routing: { status: "pending", message: "Waiting for the certificate", pending_since: since, checked_at: since },
    })));
    const link = await screen.findByRole("link", { name: "loyalty-cards.pages.example.net" });
    const said = link.closest("dd") ?? link.parentElement!.parentElement!;
    expect(said).toHaveTextContent(/WaitingWaiting for the certificateWaiting since 5 min ago.*Checked 5 min ago/);
  });
});
