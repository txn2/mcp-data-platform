import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockResetScratch, mockScratch } from "@/mocks/data/scratchStore";
import { handlers } from "@/mocks/handlers";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { ScratchTableRoutes } from "./ScratchTableRoutes";

const API = "/api/v1/tables";
const RECONCILE = "/api/v1/admin/tables/reconcile";
const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", status, detail, ...more }, { status });

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  vi.unstubAllGlobals();
  localStorage.clear();
  mockResetScratch();
});

function open(rest = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...handlers);
  renderAt(`/scratch-tables${rest}`, (at) => <ScratchTableRoutes route={at.currentPath.replace(/[?#].*$/, "")} {...at} />);
  return sent;
}
const button = (name: string | RegExp) => screen.findByRole("button", { name });
const press = async (name: string | RegExp) => fireEvent.click(await button(name));
const said = () => useToastState.getState().shown;
async function menu(of: string | RegExp) {
  fireEvent.keyDown(await button(of), { key: "Enter" });
  return screen.findByRole("menu");
}
const choose = async (of: string | RegExp, item: string | RegExp) => fireEvent.click(within(await menu(of)).getByRole("menuitem", { name: item }));
const sentTo = (sent: ReturnType<typeof serve>, method: string, end: string) => sent.find((r) => r.method === method && r.path.endsWith(end));
const rowOf = async (name: string) => (await screen.findByRole("link", { name })).closest("tr")!;
const MORE = "More actions";

describe("the list of tables", () => {
  it("says what each table is made from and which version it shows", async () => {
    open();
    const row = await rowOf("analyst_sales_region_1");
    expect(row).toHaveTextContent("Region 1.csv");
    expect(row).toHaveTextContent("Outdated");
    expect(row).toHaveTextContent("Shows version 2 of 3");
    expect(screen.getByText("63 tables")).toBeInTheDocument();
  });

  it("copies the full name from the row", async () => {
    const write = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: write } });
    open();
    fireEvent.click(within(await rowOf("analyst_store_targets_2027")).getByRole("button", { name: /Copy full name/ }));
    await waitFor(() => expect(write).toHaveBeenCalledWith("scratch.uploads.analyst_store_targets_2027"));
    expect(said()?.text).toBe("“scratch.uploads.analyst_store_targets_2027” copied");
  });

  it("updates an old table from its row", async () => {
    const sent = open("?q=glossary");
    await choose("Actions for analyst_glossary", "Update to version 5");
    await waitFor(() => expect(said()?.text).toBe("“analyst_glossary” now shows version 5"));
    expect(sentTo(sent, "POST", "/reg_7b3d90/update")?.body).toEqual({});
  });

  it("asks before it corrects a file, and says what the versions become", async () => {
    const sent = open("?q=seasonal");
    await choose("Actions for analyst_seasonal_factors", /Fix file and update/);
    expect(await screen.findByText(/saved as version 9, and version 8 stays/)).toBeInTheDocument();
    await press("Fix and update");
    await waitFor(() => expect(said()?.text).toBe("“analyst_seasonal_factors” now shows version 9"));
    expect(sentTo(sent, "POST", "/reg_e19c42/update")?.body).toEqual({ correct_file: true });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("offers the correction when the server finds only then that the file needs it", async () => {
    open("?q=glossary", http.post(`${API}/reg_7b3d90/update`, () => problem(409, "2 rows have a line break inside a value.", { type: "urn:mcp-data-platform:problem:csv-needs-repair" })));
    await choose("Actions for analyst_glossary", "Update to version 5");
    expect(await screen.findByText("Fix the file and update the table?")).toBeInTheDocument();
    expect(screen.getByText(/2 rows have a line break/)).toBeInTheDocument();
  });

  it("does not offer to remove the table of a webhook", async () => {
    open("?q=email");
    const item = within(await menu("Actions for webhook_email_events")).getByRole("menuitem", { name: /Remove/ });
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent("This table is managed by its webhook");
  });

  it("offers a table only to a reader with a connection that can hold one", async () => {
    open("", http.get(`${API}/connections`, () => HttpResponse.json({ connections: [{ name: "Salesforce", reason: "Scratch tables are not supported" }] })));
    await rowOf("analyst_customer_survey");
    expect(screen.queryByRole("button", { name: "New table" })).not.toBeInTheDocument();
  });
});

describe("making a table from a file", () => {
  async function pick(label: string, option: RegExp) {
    const box = screen.getByRole("combobox", { name: label });
    fireEvent.focus(box);
    fireEvent.click(box);
    fireEvent.click(await screen.findByRole("option", { name: option }));
  }

  it("takes the name of the file, and opens the table", async () => {
    const sent = open();
    await press("New table");
    await screen.findByRole("dialog");
    await pick("File", /Weekly sales by store/);
    await pick("Connection", /Warehouse/);
    expect(screen.getByRole("textbox", { name: "Table name" })).toHaveValue("weekly_sales_by_store");
    await screen.findByRole("checkbox", { name: /The first row contains the column names/ });
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Create table" }));
    expect(await screen.findByRole("heading", { name: "analyst_weekly_sales_by_store" })).toBeInTheDocument();
    expect(sentTo(sent, "POST", "/portal/assets/ast-weekly/tables")?.body).toMatchObject({ connection: "Warehouse", table_name: "weekly_sales_by_store", follow: true });
  });

  it("offers a corrected version for a file that cannot be read", async () => {
    const sent = open();
    await press("New table");
    await screen.findByRole("dialog");
    await pick("File", /Exchange rates/);
    await pick("Connection", /Warehouse/);
    await screen.findByRole("checkbox", { name: /The first row contains the column names/ });
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Create table" }));
    await press("Save a corrected version and create the table");
    await waitFor(() => expect(sent.filter((r) => r.method === "POST" && r.path.endsWith("/res-torn/tables"))).toHaveLength(2));
    expect(await screen.findByRole("heading", { name: "analyst_exchange_rates" })).toBeInTheDocument();
  });
});

describe("one table", () => {
  it("shows the first rows, a query and the types in words", async () => {
    open("/reg_survey");
    expect(await screen.findByText("Quick at the till")).toBeInTheDocument();
    expect(screen.getByText("4 of 12,904 rows")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Columns" })).toHaveTextContent("would_come_backYes/No BOOLEAN");
    expect(screen.getAllByText(/FROM scratch\.uploads\.analyst_customer_survey/).length).toBeGreaterThan(0);
  });

  it("keeps the page when only the rows do not load", async () => {
    open("/reg_2f1c8a", http.get(`${API}/reg_2f1c8a/rows`, () => problem(503, "The rows could not be loaded.")));
    expect(await screen.findByText("The preview could not be loaded")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy name" })).toBeInTheDocument();
  });

  it("lets it follow the file, and takes that back with the version it has then", async () => {
    const sent = open("/reg_7b3d90");
    await press("Change what happens when the file changes");
    fireEvent.click(await screen.findByRole("radio", { name: /Always use the latest version/ }));
    expect(screen.getByText("The table is updated to version 5 immediately.")).toBeInTheDocument();
    await press("Save");
    await waitFor(() => expect(said()?.text).toBe("The table now follows the file"));
    expect(sentTo(sent, "PATCH", "/reg_7b3d90")).toMatchObject({ body: { follows: true } });
    said()?.undo?.();
    await waitFor(() => expect(sent.filter((r) => r.method === "PATCH")).toHaveLength(2));
    expect(sent.filter((r) => r.method === "PATCH")[1]?.body).toEqual({ follows: false });
  });

  it("puts a type that does not fit beside its field, and keeps what was typed", async () => {
    open("/reg_2f1c8a", http.patch(`${API}/reg_2f1c8a`, () => problem(409, "Line 7: “soon” is not a date. The table keeps its old columns.", { line: 7, column: "opened" })));
    await choose(MORE, "Edit columns…");
    fireEvent.change(await screen.findByRole("textbox", { name: "Column 1, name" }), { target: { value: "shop" } });
    await press("Save");
    const type = await screen.findByRole("combobox", { name: "Column 3, type" });
    await waitFor(() => expect(type).toHaveAccessibleDescription(/Line 7: “soon” is not a date/));
    expect(screen.getByRole("textbox", { name: "Column 1, name" })).toHaveValue("shop");
  });

  it("shows what a colleague changed meanwhile, and saves on top of it only when asked to", async () => {
    const sent = open("/reg_2f1c8a");
    await choose(MORE, "Edit columns…");
    const name = await screen.findByRole("textbox", { name: "Column 1, name" });
    // A colleague stops it at its version while the form is open.
    Object.assign(mockScratch.tables.find((t) => t.id === "reg_2f1c8a")!, { follows: false, base_version: "7" });
    fireEvent.change(name, { target: { value: "shop" } });
    await press("Save");
    expect(await screen.findByText("Your changes have not been saved.")).toBeInTheDocument();
    expect(screen.getByText("Stay on this version")).toBeInTheDocument();
    expect(sent.filter((r) => r.method === "PATCH")).toHaveLength(1);
    await press("Use my values");
    await press("Save");
    await waitFor(() => expect(said()?.text).toBe("Columns changed"));
    expect(mockScratch.tables.find((t) => t.id === "reg_2f1c8a")).toMatchObject({ follows: false, declared_columns: expect.arrayContaining([expect.objectContaining({ name: "shop" })]) });
  });

  it("changes one of many columns, and sends all of them in their order", async () => {
    const sent = open("/reg_c71b45", http.get(`${API}/reg_c71b45/detail`, async () => HttpResponse.json({ ...(await wide()), state: "pinned" })));
    await choose(MORE, "Edit columns…");
    const box = await screen.findByRole("combobox", { name: "Column" });
    fireEvent.focus(box);
    fireEvent.change(box, { target: { value: "value_6" } });
    fireEvent.click(await screen.findByRole("option", { name: /value_6/ }));
    fireEvent.change(screen.getByRole("textbox", { name: "New name" }), { target: { value: "returns" } });
    await press("Save");
    await waitFor(() => expect(sentTo(sent, "PATCH", "/reg_c71b45")).toBeTruthy());
    const { columns } = sentTo(sent, "PATCH", "/reg_c71b45")?.body as { columns: { name: string }[] };
    expect(columns).toHaveLength(8);
    expect(columns[5]?.name).toBe("returns");
  });

  it("names what stops working before it removes the table, and goes back to the list", async () => {
    const sent = open("/reg_2f1c8a");
    await choose(MORE, "Remove table…");
    expect(await screen.findByText("The automation “nightly-revenue-sync” uses this table and will stop working.")).toBeInTheDocument();
    await press("Remove table");
    expect(await screen.findByRole("heading", { name: "Scratch tables" })).toBeInTheDocument();
    expect(sentTo(sent, "DELETE", "/reg_2f1c8a")).toBeTruthy();
    expect(said()?.text).toBe("“analyst_store_targets_2027” was removed");
  });

  it("counts what uses the table and cannot be opened, each kind by itself", async () => {
    open("/reg_c71b45");
    expect(await screen.findByText("2 automations and 1 prompt you do not have access to")).toBeInTheDocument();
  });

  it("says so when the connection kept the table", async () => {
    open("/reg_2f1c8a", http.delete(`${API}/reg_2f1c8a`, () => HttpResponse.json({ id: "reg_2f1c8a", left: true })));
    await choose(MORE, "Remove table…");
    await waitFor(() => expect(screen.getByRole("button", { name: "Remove table" })).toBeEnabled());
    await press("Remove table");
    await waitFor(() => expect(said()?.text).toMatch(/was removed from the list, but could not be deleted from the database\. An administrator can remove it under Reconcile\./));
  });

  it("keeps the question open with the reason when it is not removed", async () => {
    open("/reg_2f1c8a", http.delete(`${API}/reg_2f1c8a`, () => problem(502, "The connection did not answer.")));
    await choose(MORE, "Remove table…");
    await screen.findByText(/will stop working/);
    await press("Remove table");
    expect(await screen.findByText(/The table could not be removed. The connection did not answer./)).toBeInTheDocument();
  });

  it("tells a reader who can update a table that is not theirs", async () => {
    localStorage.setItem("mock-persona", "analyst");
    signIn("sarah.chen@example.com", false);
    open("/reg_c71b45");
    expect(await screen.findByText(/or an administrator can update it/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Update to version/ })).not.toBeInTheDocument();
  });

  it("offers no link to a file the reader cannot open, and says so", async () => {
    localStorage.setItem("mock-persona", "analyst");
    signIn("sarah.chen@example.com", false);
    open("/reg_budget");
    expect(await screen.findByText("You do not have access to this file")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Budget 2026.parquet" })).not.toBeInTheDocument();
    cleanup();
    open("?q=budget");
    const item = within(await menu("Actions for finance_budget_2026")).getByRole("menuitem", { name: /Open file/ });
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveTextContent("You do not have access to this file");
  });

  it("links to the file for an administrator", async () => {
    open("/reg_budget");
    expect(await screen.findByRole("link", { name: "Budget 2026.parquet" })).toBeInTheDocument();
  });

  it("says where to go when there is no such table", async () => {
    open("/reg_nothing");
    expect(await screen.findByText("This table was not found")).toBeInTheDocument();
    await press("Go to Scratch tables");
    expect(await screen.findByRole("heading", { name: "Scratch tables" })).toBeInTheDocument();
  });
});

const wide = async () => ({
  id: "reg_c71b45", name: "wide", full_name: "scratch.uploads.wide", connection: "Warehouse", source: { kind: "resource", id: "res-008", name: "Wide.csv", missing: false, may_open: true },
  version: 1, newest_version: 1, follows: false, may_correct: false, columns: 8, made_by: "sarah.chen@example.com", made_at: "2026-01-05T10:00:00Z", may_change: true, format: "csv",
  declared_columns: Array.from({ length: 8 }, (_, i) => ({ name: `value_${i + 1}`, type: "VARCHAR" })), header_line: true, own_columns: false, all_text: false, corrects_file: false, base_version: "1", used_by: { data: [], total: 0, hidden: 0 },
});

describe("reconcile", () => {
  it("opens with a table that the list has no entry of", async () => {
    open("/reconcile");
    expect(await screen.findByRole("checkbox", { name: /Select all 4/ })).toBeInTheDocument();
    expect(mockScratch.found.Warehouse!.drifted.some((d) => !d.table)).toBe(true);
  });

  it("removes what is chosen, never what was made elsewhere", async () => {
    const sent = open("/reconcile");
    expect(await screen.findByText("Created outside this portal. It cannot be removed here.")).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: "analyst_store_test" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("checkbox", { name: /Select all 4 that can be removed/ }));
    fireEvent.click(screen.getByRole("checkbox", { name: /finance_price_list/ }));
    await press("Remove 5…");
    expect(await screen.findByText("4 tables are deleted:")).toBeInTheDocument();
    expect(screen.getByText("1 entry is removed from the list:")).toBeInTheDocument();
    await press("Remove 5");
    expect(await screen.findByText("5 removed.")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    const { repair } = sentTo(sent, "POST", "/admin/tables/reconcile")?.body as { repair: { action: string }[] };
    expect(repair.filter((r) => r.action === "drop")).toHaveLength(4);
    expect(repair).toContainEqual({ action: "forget", registration_id: "reg_5d11" });
  });

  it("names what was not removed, with the reason", async () => {
    open("/reconcile", http.post(RECONCILE, () => HttpResponse.json({ outcomes: [{ action: "drop", table: "analyst_price_list", done: false, reason: "It is in the list again." }] })));
    fireEvent.click(await screen.findByRole("checkbox", { name: /analyst_price_list/ }));
    await press("Remove 1…");
    await press("Remove 1");
    expect(await screen.findByText("Nothing was removed.")).toBeInTheDocument();
    expect(screen.getByText(/It is in the list again/)).toBeInTheDocument();
  });

  it("makes a table again that reads from another place", async () => {
    const sent = open("/reconcile"); fireEvent.click((await screen.findAllByRole("button", { name: "Recreate table" }))[0]!);
    await waitFor(() => expect(said()?.text).toBe("“finance_budget_2026” now reads its own file"));
    expect(sentTo(sent, "POST", "/reg_budget/update")).toBeTruthy();
  });

  it("says in one sentence that a connection is in order", async () => {
    open("/reconcile?connection=Reports");
    expect(await screen.findByText("No problems found")).toBeInTheDocument();
  });

  it("is not for everyone", async () => {
    signIn("sarah.chen@example.com", false);
    const sent = open("/reconcile");
    expect(await screen.findByText("This page is for administrators")).toBeInTheDocument();
    expect(sent.some((r) => r.path.includes("reconcile"))).toBe(false);
  });
});
