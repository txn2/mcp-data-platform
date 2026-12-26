import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { inApp } from "@/lib/inApp";
import { hushToast, useToastState } from "@/lib/toast";
import { importsNow, resetImports, setImports, startImport, stopImport } from "@/mocks/data/catalogImports";
import { neverScanned, resetScans, saveScanSettings, scanSettings, scansNow } from "@/mocks/data/catalogScans";
import { catalogAdminHandlers } from "@/mocks/handlers/catalogAdmin";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { renderAt, serve } from "@/test/serve";
import { signIn } from "@/test/applicationHarness";
import { CatalogPages } from "./CatalogPages";
import { addressProblem } from "./imports/ImportForm";
import { kindOf, placeOf, sayFailure } from "./imports/words";
import { entryWord, isUnder, readEntry, tidied, withEntries } from "./settings/entries";
import { readInterval, sayEvery, sayMoment, sayNext } from "./words";

const BASE = "/api/v1/admin/catalog";

beforeEach(() => signIn("admin@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  resetScans();
  resetImports();
  vi.unstubAllGlobals();
});

function open(address: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...catalogAdminHandlers, ...sharedHandlers);
  renderAt(`/admin/catalog${address}`, ({ currentPath, onNavigate }) => {
    const path = inApp(currentPath);
    return <CatalogPages route={path.split(/[?#]/)[0]!} currentPath={path} onNavigate={onNavigate} />;
  });
  return sent;
}

type Among = Pick<typeof screen, "findByRole">;
const press = async (name: string | RegExp, among: Among = screen) => fireEvent.click(await among.findByRole("button", { name }));
const choose = async (row: string, action: string | RegExp) => {
  fireEvent.pointerDown(await screen.findByRole("button", { name: `Actions for ${row}` }), { button: 0, ctrlKey: false });
  fireEvent.click(await screen.findByRole("menuitem", { name: action }));
};
const sheet = async (name: string | RegExp) => within(await screen.findByRole("dialog", { name }));
const said = () => useToastState.getState().shown;
const says = (text: string | RegExp) => waitFor(() => expect(said()?.text).toMatch(text));
const undo = async () => {
  said()!.undo!();
  await waitFor(() => expect(said()?.text).toBe("Undone"));
};
const breaks = (method: "get" | "post" | "put", path: string, status = 500, body: object = {}) =>
  http[method](`${BASE}/${path}`, () => HttpResponse.json({ status, detail: "the database did not answer", ...body }, { status }));
const FIRST = { type: "urn:mcp-data-platform:problem:changed-since", changed_by: "lisa.chang@example.com" };
const pick = async (field: string, text: string, option: RegExp | string) => {
  const box = await screen.findByRole("combobox", { name: field });
  fireEvent.focus(box);
  fireEvent.change(box, { target: { value: text } });
  fireEvent.click(await screen.findByRole("option", { name: option }));
};
const left = (connection: string) => scanSettings().exclusions.find((x) => x.connection === connection)?.entries;

describe("scans", () => {
  it("lists every connection, the problems first, each with its reason", async () => {
    open("");
    const rows = await screen.findAllByRole("row");
    expect(rows[1]).toHaveTextContent(/acme-staging.*Failed.*connection refused/);
    expect(screen.getByRole("row", { name: /acme-warehouse/ })).toHaveTextContent("8 parts could not be read: archive, legacy.region_1, legacy.region_2 and 5 more");
    expect(screen.getByRole("row", { name: /acme-analytics-api/ })).toHaveTextContent("No description of its operations is stored");
    expect(screen.getByRole("row", { name: /acme-ledger-api/ })).toHaveTextContent("It was added after the last scan");
    expect(screen.getByText(/The last scan started .+ and took .+\. The next one starts/)).toBeInTheDocument();
  });

  it("saves the whole list as it is narrowed", async () => {
    const save = vi.fn(() => "blob:x");
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: save, revokeObjectURL: vi.fn() }));
    const sent = open("?f.kind=api&sort=-name");
    await screen.findAllByRole("row");
    fireEvent.pointerDown(await screen.findByRole("button", { name: "More for this list" }), { button: 0, ctrlKey: false });
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Download this list/ }));
    await waitFor(() => expect(save).toHaveBeenCalled());
    const file = sent.find((r) => r.path.includes("/scans/list/export?"))!.path;
    expect(file).toContain("kind=api");
    expect(file).toContain("sort=-name");
  });

  it("shows one that was partly read whole, and leads to its connection", async () => {
    open("?open=trino/acme-warehouse");
    const one = await sheet("acme-warehouse");
    expect(await one.findByText("The last scan could not read 8 parts")).toBeInTheDocument();
    expect(one.queryByText("legacy.region_7")).toBeNull();
    fireEvent.click(one.getByRole("button", { name: "Show all 8" }));
    expect(one.getByText("legacy.region_7")).toBeInTheDocument();
    expect(one.getByText(/They are marked in the catalog, and what people wrote is kept/)).toBeInTheDocument();
    fireEvent.click(one.getByRole("link", { name: "Open the connection" }));
    expect(window.location.pathname).toBe("/admin/connections/trino/acme-warehouse");
  });

  it("says what a failed scan leaves, with the whole answer", async () => {
    const copied = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText: copied } });
    open("?open=trino/acme-staging");
    const one = await sheet("acme-staging");
    expect(await one.findByText(/What earlier scans found stays in the catalog: 31 tables and views/)).toBeInTheDocument();
    await press("Copy", one);
    expect(copied).toHaveBeenCalledWith(expect.stringContaining("connection refused"));
  });

  it("says why nothing was found, and why nothing is known yet", async () => {
    open("?open=api/acme-analytics-api");
    expect(await (await sheet("acme-analytics-api")).findByText(/Give the connection an API catalog/)).toBeInTheDocument();
    cleanup();
    open("?open=api/acme-ledger-api");
    expect(await (await sheet("acme-ledger-api")).findByText(/The next scan reads it too/)).toBeInTheDocument();
  });

  it("opens one that is not on the page, and says when there is none", async () => {
    open("?q=billing&open=trino/store-server-052");
    expect(await (await sheet("store-server-052")).findByText("The last scan read everything")).toBeInTheDocument();
    cleanup();
    open("?open=trino/nowhere");
    expect(await screen.findByText("This connection was not found")).toBeInTheDocument();
  });

  it("scans everything, shows how far it is, and says how it ended", { timeout: 15_000 }, async () => {
    let answers = 0;
    const list = http.get(`${BASE}/scans/list`, () => {
      const { items, more } = scansNow();
      const running = answers++ === 1 ? { everything: true, finished: 1, total: items.length } : undefined;
      const filters = { result: [{ value: "failed", count: 2 }, { value: "partly", count: 1 }] };
      return HttpResponse.json({ items: items.slice(0, 5), total: 61, all: 61, filters, page: 1, per_page: 50, ...more, running });
    });
    const sent = open("", list, http.post(`${BASE}/scans`, () => HttpResponse.json({ status: "requested" }, { status: 202 })));
    await press("Scan now");
    expect(await screen.findByText("All connections are being scanned")).toBeInTheDocument();
    expect(screen.getByText("1 of 61 are finished")).toBeInTheDocument();
    expect(sent.find((r) => r.method === "POST")?.body).toBeUndefined();
    await waitFor(() => expect(said()?.text).toBe("All 61 connections are scanned. 2 connections failed. 1 was only partly read."), { timeout: 6_000 });
  });

  it("scans one connection, and says what was found", { timeout: 15_000 }, async () => {
    const sent = open("?q=billing");
    await choose("acme-billing-api", "Scan this connection");
    expect(await screen.findByText("One connection is being scanned")).toBeInTheDocument();
    expect(sent.find((r) => r.method === "POST")?.body).toEqual({ connection_kind: "api", connection: "acme-billing-api" });
    await waitFor(() => expect(said()?.text).toBe("“acme-billing-api” is scanned: 48 operations"), { timeout: 8_000 });
  });

  it("says when a scan was not started, in the list and beside it", async () => {
    open("?open=api/acme-billing-api", breaks("post", "scans", 404));
    const one = await sheet("acme-billing-api");
    await press("Scan this connection", one);
    expect(await one.findByRole("alert")).toHaveTextContent("The scan was not started. The database did not answer.");
  });

  it("speaks of the first scan before there was one", async () => {
    neverScanned();
    open("?open=api/acme-billing-api");
    expect(await screen.findByText(/No scan has run yet\. The first one starts within a minute/)).toBeInTheDocument();
    expect(await (await sheet("acme-billing-api")).findByText(/No scan has run yet, so its tables or operations are not in the catalog yet/)).toBeInTheDocument();
  });

  it("says when the list did not load, and offers a first step when there is nothing to scan", async () => {
    open("", breaks("get", "scans/list"));
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
    cleanup();
    open("", http.get(`${BASE}/scans/list`, () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, state: { next_at: new Date().toISOString(), everything: false }, scan_interval: "6h" })));
    expect(await screen.findByText("No connection can be scanned")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open Connections" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Scan now" })).toBeNull();
  });

  it("goes to the other parts, and to what the catalog has", async () => {
    open("?q=billing");
    await choose("acme-billing-api", "Show what it has in the catalog");
    expect(window.location.pathname + window.location.search).toBe("/knowledge/catalog?f.connection=api%2Facme-billing-api");
    cleanup();
    open("");
    fireEvent.click(await screen.findByRole("link", { name: "Change how often" }));
    expect(await screen.findByRole("heading", { name: "What is left out" })).toBeInTheDocument();
    expect(window.location.pathname).toBe("/admin/catalog/settings");
  });
});

describe("what scans leave out", () => {
  it("leaves out a part that the last scan found, says what goes, and takes it back", async () => {
    open("/settings");
    await press("Leave something out…");
    await pick("Connection", "warehouse", /^acme-warehouse/);
    await pick("What to leave out", "goods", /^hive\.goods(?!\.)/);
    const form = await sheet(/Leave out more/);
    expect(form.getByText("4 tables and views leave the catalog")).toBeInTheDocument();
    await press("Leave out", form);
    await says(/“hive.goods” of “acme-warehouse” is left out from the next scan on/);
    expect(left("acme-warehouse")).toContain("hive.goods");
    await undo();
    expect(left("acme-warehouse")).not.toContain("hive.goods");
  });

  it("takes a name that the last scan did not find, and says so", async () => {
    open("?q=acme-warehouse");
    await choose("acme-warehouse", "Leave out more…");
    await pick("What to leave out", "hive.Scratch2", /hive\.Scratch2/);
    const form = await sheet("Leave out more");
    expect(form.getByText(/The last scan did not find/)).toHaveTextContent("hive.Scratch2. Capital letters count.");
    await press("Leave out", form);
    await says(/hive.Scratch2/);
    expect(left("acme-warehouse")).toContain("hive.Scratch2");
  });

  it("asks for a part before it saves, and offers none that is left out already", async () => {
    open("?q=acme-warehouse");
    await choose("acme-warehouse", "Leave out more…");
    const form = await sheet("Leave out more");
    await press("Leave out", form);
    expect(await form.findByText("Choose at least one part.")).toBeInTheDocument();
    fireEvent.change(form.getByRole("combobox"), { target: { value: "hive.scratch.trial_1" } });
    expect(await screen.findByRole("option", { name: /It is left out with hive\.scratch/ })).toHaveAttribute("aria-disabled", "true");
  });

  it("keeps the form when somebody was first, and saves on a second try", async () => {
    let first = true;
    const clash = http.put(`${BASE}/settings`, () => {
      if (!first) return undefined;
      first = false;
      saveScanSettings({ scan_interval: "12h", exclusions: scanSettings().exclusions }, "lisa.chang@example.com");
      return HttpResponse.json({ status: 412, detail: "changed", ...FIRST }, { status: 412 });
    });
    open("?q=acme-warehouse", clash);
    await choose("acme-warehouse", "Leave out more…");
    await pick("What to leave out", "goods", /^hive\.goods(?!\.)/);
    const form = await sheet("Leave out more");
    await press("Leave out", form);
    expect(await form.findByRole("alert")).toHaveTextContent("Another administrator changed the settings a moment ago");
    await press("Try again", form);
    await says(/hive.goods/);
    expect(scanSettings().scan_interval).toBe("12h");
  });

  it("scans a part again with one press, and takes that back", async () => {
    open("/settings");
    await press("Scan imports again");
    await says("“imports” is in the catalog again after the next scan");
    expect(left("acme-warehouse")).not.toContain("imports");
    await undo();
    expect(left("acme-warehouse")).toContain("imports");
  });

  it("clears away what a deleted connection left behind", async () => {
    open("/settings");
    await press("Show all 17");
    expect(screen.getByText("This connection was deleted")).toBeInTheDocument();
    await press("Remove these of old-warehouse");
    await says("The entries of “old-warehouse” are removed");
    expect(left("old-warehouse")).toBeUndefined();
  });

  it("says when a change was not saved", async () => {
    open("/settings", breaks("put", "settings"));
    await press("Scan imports again");
    await says("It was not changed. The database did not answer.");
  });

  it("keeps what was chosen when it was not saved", async () => {
    open("/settings", breaks("put", "settings"));
    await press("Change how often scans run");
    const form = await sheet("How often scans run");
    fireEvent.click(form.getByRole("radio", { name: "Once a day" }));
    await press("Save", form);
    expect(await form.findByText(/The database did not answer\. Your choices are still here\./)).toBeInTheDocument();
    expect(form.getByRole("radio", { name: "Once a day" })).toBeChecked();
  });

  it("changes how often scans run, to a usual time or to one's own", async () => {
    open("/settings");
    await press("Change how often scans run");
    const form = await sheet("How often scans run");
    fireEvent.click(form.getByRole("radio", { name: "Once a day" }));
    await press("Save", form);
    await says(/^Scans run once a day now\. The next one starts/);
    expect(await screen.findByText("once a day")).toBeInTheDocument();
    await press("Change how often scans run");
    const again = await sheet("How often scans run");
    fireEvent.click(again.getByRole("radio", { name: "Another time" }));
    fireEvent.change(again.getByRole("textbox", { name: /Time between two scans/ }), { target: { value: "0" } });
    await press("Save", again);
    expect((await again.findAllByRole("alert")).length).toBeGreaterThan(0);
  });

  it("warns of very frequent scans, and says when nothing is left out", async () => {
    saveScanSettings({ scan_interval: "5m0s", exclusions: [] });
    open("/settings");
    expect(await screen.findByText(/can slow a database down/)).toBeInTheDocument();
    expect(screen.getByText("Nothing is left out. Every connection is scanned completely.")).toBeInTheDocument();
  });

  it("says when the settings did not load", async () => {
    open("/settings", breaks("get", "settings"));
    expect(await screen.findByText(/Scans still run as they are set/)).toBeInTheDocument();
  });
});

describe("API descriptions", () => {
  it("lists the files, and which are no longer read", async () => {
    open("/descriptions?q=billing");
    expect(await screen.findByRole("row", { name: /^billing-2024\.yaml/ })).toHaveTextContent("Not found by the last scan");
    expect(screen.getByRole("row", { name: /old-billing\.json/ })).toHaveTextContent("This connection was deleted");
  });

  it("asks for the order of the files by their name", async () => {
    const sent = open("/descriptions?sort=-name");
    await screen.findAllByRole("row", { name: /stock-/ });
    expect(sent.some((r) => r.path.includes("sort=-name"))).toBe(true);
  });

  it("shows a file with line breaks, says what became of it, and saves the original", async () => {
    const save = vi.fn(() => "blob:x");
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: save, revokeObjectURL: vi.fn() }));
    open("/descriptions?open=description-2");
    const one = await sheet("old-billing.json");
    expect(await one.findByText("Shown with line breaks. The download is the original.")).toBeInTheDocument();
    expect(one.getByText(/The file is the last one that a scan read/)).toBeInTheDocument();
    expect(one.queryByRole("link", { name: "acme-old-billing" })).toBeNull();
    await press("Download", one);
    await waitFor(() => expect(save).toHaveBeenCalled());
  });

  it("says what assistants cannot read, and where a file is changed", async () => {
    open("/descriptions?open=description-5");
    expect(await (await sheet("schema.graphql")).findByText("Assistants can read only the first 1 MB of this file.")).toBeInTheDocument();
    cleanup();
    open("/descriptions?open=description-4");
    const one = await sheet("ledger.json");
    expect(await one.findByText(/made from WSDL/)).toBeInTheDocument();
    fireEvent.click(one.getByRole("link", { name: "Open the API catalog" }));
    expect(window.location.pathname).toBe("/admin/api-catalogs/ledger");
  });

  it("shows an empty file, one from another page, and none at all", async () => {
    open("/descriptions?open=description-7");
    expect(await (await sheet("empty.yaml")).findByText("The file is empty.")).toBeInTheDocument();
    cleanup();
    open("/descriptions?q=billing&open=description-58");
    expect(await sheet(/\.yaml$/)).toBeTruthy();
    cleanup();
    open("/descriptions?open=nothing");
    expect(await screen.findByText("This description was not found")).toBeInTheDocument();
  });

  it("keeps what is known when the content did not load, or was not saved", async () => {
    open("/descriptions?open=description-1", breaks("get", "documents/api/:connection/:file"));
    const one = await sheet("billing.yaml");
    expect(await one.findByText(/The content/)).toBeInTheDocument();
    expect(one.getByText("OpenAPI, YAML")).toBeInTheDocument();
    await press("Download", one);
    await says(/“billing.yaml” was not downloaded/);
  });
});

describe("imports from DataHub", () => {
  const start = async () => press("Import from DataHub…");
  const form = () => sheet("Import from DataHub");

  it("lists who imported what, and what came of it", async () => {
    open("/import");
    const failed = await screen.findByRole("row", { name: /The portal/ });
    expect(failed).toHaveTextContent(/Failed.*no such host/);
    expect(failed).toHaveTextContent("Not known");
    expect(screen.getByText(/It was imported\. The portal does not import it again by itself/)).toBeInTheDocument();
  });

  it("starts the one in the configuration without an address or a token, and follows it", async () => {
    const sent = open("/import");
    await start();
    await press("Import", await form());
    const one = await sheet("Import from datahub.example.com:8080");
    expect(await one.findByRole("heading", { name: "The import is running" })).toBeInTheDocument();
    expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/imports"))?.body).toEqual({});
  });

  it("asks for an address and a token of another one, and says a refusal beside its field", async () => {
    open("/import");
    await start();
    const it = await form();
    fireEvent.click(it.getByRole("radio", { name: /Another one/ }));
    await press("Import", it);
    expect(await it.findByText("Type the address.")).toBeInTheDocument();
    expect(it.getByText("Type a token.")).toBeInTheDocument();
    fireEvent.change(it.getByRole("textbox", { name: "Address of DataHub" }), { target: { value: "https://datahub-new.example.com" } });
    fireEvent.change(it.getByLabelText("Access token"), { target: { value: "wrong-one" } });
    await press("Import", it);
    expect(await it.findByText("DataHub did not accept this token. Make a new one there and type it here.")).toBeInTheDocument();
    await waitFor(() => expect(it.getByLabelText("Access token")).toHaveFocus());
    fireEvent.change(it.getByLabelText("Access token"), { target: { value: "right-one" } });
    await press("Import", it);
    expect(await sheet("Import from datahub-new.example.com")).toBeTruthy();
  });

  it("says beside the choice why the DataHub in the configuration cannot be used", async () => {
    open("/import", breaks("post", "imports", 400, { type: "urn:mcp-data-platform:problem:datahub-address" }));
    await start();
    const it = await form();
    await press("Import", it);
    expect(await it.findByText("The database did not answer.")).toBeInTheDocument();
    expect(it.queryByText("The import was not started.")).toBeNull();
  });

  it("asks for the address at once where none is in the configuration, and says when a start failed", async () => {
    setImports({ configured: null });
    neverScanned();
    open("/import", breaks("post", "imports", 409));
    await start();
    const it = await form();
    expect(it.queryByRole("radio")).toBeNull();
    expect(await it.findByText("No connection was scanned yet.")).toBeInTheDocument();
    fireEvent.change(it.getByRole("textbox", { name: "Address of DataHub" }), { target: { value: "https://datahub-new.example.com" } });
    fireEvent.change(it.getByLabelText("Access token"), { target: { value: "example" } });
    await press("Import", it);
    expect(await it.findByRole("alert")).toHaveTextContent("The import was not started. The database did not answer.");
  });

  it("stops one after asking, and keeps the way to do it again", { timeout: 15_000 }, async () => {
    const { id } = startImport("https://datahub-new.example.com")!;
    open(`/import?open=${id}`);
    const one = await sheet("Import from datahub-new.example.com");
    await press("Stop", one);
    await press("Stop the import", await sheet("Stop the import?"));
    expect(await one.findByText("The import was stopped", {}, { timeout: 6_000 })).toBeInTheDocument();
    expect(one.getByText(/Start it again to finish it/)).toBeInTheDocument();
    await press("Import again…", one);
    expect((await form()).getByRole("textbox", { name: "Address of DataHub" })).toHaveValue("https://datahub-new.example.com");
  });

  it("holds a second import while one is running, and says how it ended", { timeout: 15_000 }, async () => {
    const { id } = startImport("https://datahub-new.example.com")!;
    open("/import");
    await screen.findByRole("row", { name: /datahub-new.*Running/ });
    expect(screen.getByRole("button", { name: /Import from DataHub…/ })).toHaveAttribute("aria-disabled", "true");
    stopImport(id);
    await waitFor(() => expect(said()?.text).toBe("The import from “datahub-new.example.com” was stopped"), { timeout: 6_000 });
  });

  it("says what came over and what did not, by reason and by name", async () => {
    open("/import?open=import-2");
    const one = await sheet("Import from datahub.example.com:8080");
    expect(await one.findByText("42 glossary terms, 6 glossary groups, 18 tags, 5 domains, 3 data products")).toBeInTheDocument();
    const list = await one.findByRole("list", { name: "What was not imported" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(50);
    await press("Show 50 more", one);
    await waitFor(() => expect(within(list).getAllByRole("listitem")).toHaveLength(100));
    await press(/It refers to something that was not imported/, one);
    await waitFor(() => expect(one.queryAllByText(/budget_2023/)).toEqual([]));
    fireEvent.click((await one.findAllByRole("link", { name: "How we count a sale" }))[0]!);
    expect(window.location.pathname).toBe("/knowledge/pages/kp-seed-1");
  });

  it("offers everything again when nothing matches", async () => {
    open("/import?open=import-1");
    const one = await sheet("Import from datahub.example.com:8080");
    fireEvent.change(await one.findByRole("searchbox", { name: "Search what was not imported" }), { target: { value: "nothing like it" } });
    await press("Show everything", one);
    expect(await one.findByText("orders_stream_1")).toBeInTheDocument();
  });

  it("explains a failure, an interruption and an import with nothing left out", async () => {
    open("/import?open=import-3");
    const failed = await sheet("Import from datahub.example.com:8080");
    expect(await failed.findByText(/The portal did not find the server datahub\.example\.com/)).toBeInTheDocument();
    expect(failed.getByText(/lookup datahub\.example\.com: no such host/)).toBeInTheDocument();
    cleanup();
    open("/import?open=import-4");
    expect(await screen.findByText(/The portal was restarted before the import ended/)).toBeInTheDocument();
    cleanup();
    open("/import?open=import-6");
    expect(await screen.findByText("Nothing was left out.")).toBeInTheDocument();
  });

  it("says what the portal does by itself before the first import", async () => {
    setImports({ runs: [{ ...importsNow().runs.find((r) => r.id === "import-3")!, starts_again: true }] });
    open("/import?open=import-3");
    expect(await screen.findByText(/is in the configuration of this portal/)).toBeInTheDocument();
    expect(await screen.findByText(/The portal starts it again by itself after the next scan/)).toBeInTheDocument();
  });

  it("says when the imports, one of them or what it left out did not load", async () => {
    open("/import", breaks("get", "imports/list"));
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
    cleanup();
    open("/import?open=nothing");
    expect(await screen.findByText("This import was not found")).toBeInTheDocument();
    cleanup();
    open("/import?open=import-1", breaks("get", "imports/:id/skipped"));
    expect(await screen.findByText(/The list/)).toBeInTheDocument();
    expect(screen.getByText("What was imported")).toBeInTheDocument();
  });
});

describe("the words", () => {
  const now = new Date(2026, 11, 24, 16, 0);
  it("says times as people do", () => {
    expect(sayMoment(new Date(2026, 11, 24, 19, 55), now)).toBe("today at 7:55 PM");
    expect(sayMoment(new Date(2026, 11, 25, 1, 5), now)).toBe("tomorrow at 1:05 AM");
    expect(sayMoment(new Date(2026, 11, 23, 9, 0), now)).toBe("yesterday at 9:00 AM");
    expect(sayMoment(new Date(2026, 11, 3, 9, 0), now)).toBe("on December 3 at 9:00 AM");
    expect(sayNext(new Date(2026, 11, 24, 15, 0).toISOString(), now)).toBe("The next one starts within a minute.");
    expect(["1h0m0s", "24h", "90m", "168h0m0s", "6h", "5400s"].map((t) => sayEvery(readInterval(t)))).toEqual(["every hour", "once a day", "every 90 minutes", "every 7 days", "every 6 hours", "every 90 minutes"]);
  });

  it("knows what a name stands for, and what holds it", () => {
    expect(["hive", "hive.sales", 'hive."sales.eu".receipts'].map((e) => entryWord("trino", e))).toEqual(["Catalog", "Schema", "Table"]);
    expect(entryWord("trino", 'hive."sales.eu"')).toBe("Schema");
    expect(entryWord("api", "pets.list")).toBe("Operation");
    expect(["query", "mutation", "type", "mutation.createOrder", "query.orders"].map((e) => entryWord("graphql", e))).toEqual(["All queries", "All mutations", "Part", "Mutation", "Query"]);
    expect(isUnder("trino", "hive.sales.receipts", "hive.sales")).toBe(true);
    expect(isUnder("trino", "hive.sales2", "hive.sales")).toBe(false);
    expect(isUnder("api", "pets.list", "pets")).toBe(false);
    expect(tidied("trino", ["hive.sales", "hive.sales.receipts", "imports", "imports"])).toEqual(["hive.sales", "imports"]);
    expect([" .hive. ", "two words", "a,b", ""].map(readEntry)).toEqual(["hive", null, null, null]);
  });

  it("changes the entries of one connection in its place", () => {
    const [a, b] = [{ connection_kind: "trino", connection: "a", entries: ["x"] }, { connection_kind: "trino", connection: "b", entries: ["y"] }] as const;
    const all = [a, b].map((x) => ({ ...x, entries: [...x.entries] }));
    expect(withEntries(all, a, ["x", "z"]).map((x) => x.connection)).toEqual(["a", "b"]);
    expect(withEntries(all, a, [])).toEqual([b]);
    expect(withEntries(all, { connection_kind: "api", connection: "a" }, ["c"])).toHaveLength(3);
  });

  it("checks an address, and names what DataHub calls by names of its own", () => {
    expect(["https://datahub.example.com:8080", "datahub.example.com", "ftp://example.com", "https://me:secret@example.com"].map(addressProblem)).toEqual(["", "Type a full address that starts with https:// or http://.", "Type a full address that starts with https:// or http://.", "Type the address without a name and a password."]);
    const item = { position: 1, name: "", urn: "", code: "kept" as const, reason: "" };
    expect(kindOf({ ...item, kind: "mlModel" })).toBe("Ml model");
    expect(kindOf({ ...item, kind: "dataset", aspect: "description" })).toBe("Description of a table");
    expect(placeOf({ kind: "table", id: "mcp:dataset:(trino,a,b.c)", name: "c" }).path).toContain("/knowledge/catalog?ref=");
    expect(placeOf({ kind: "table", id: "nothing", name: "c" }).path).toBeNull();
    expect(placeOf({ kind: "somewhere", id: "1", name: "" })).toEqual({ word: "place", path: undefined });
    const failed = importsNow().runs[2]!;
    expect(sayFailure({ ...failed, error: "the server answered 502 Bad Gateway" })).toBe("DataHub stopped answering. Try again later.");
    expect(sayFailure({ ...failed, error: "something" })).toBe("The import could not be completed. The technical details say why.");
  });
});
