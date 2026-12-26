import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { StorageReport, StoreView } from "@/api/admin/types";
import { hushToast, useToastState } from "@/lib/toast";
import { mockStorageReport } from "@/mocks/data/storage";
import { problem } from "@/mocks/handlers/answers";
import { storageHandlers } from "@/mocks/handlers/storage";
import { signIn } from "@/test/applicationHarness";
import { renderWithQuery, serve } from "@/test/serve";
import { byDay } from "./History";
import { StoragePage } from "./StoragePage";
import { entryPage, sayFull, sayPurpose } from "./stores";

const STORAGE = "/api/v1/admin/storage";
const DAY = 86_400_000;

let went = "";
function Shown() {
  const [path, setPath] = useState("");
  went = path;
  return <StoragePage onNavigate={setPath} />;
}

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  localStorage.clear();
});

function open(...first: HttpHandler[]) {
  const sent = serve(...first, ...storageHandlers);
  renderWithQuery(<Shown />);
  return sent;
}
/** The report with some of it changed. */
const report = (change: (r: StorageReport) => Partial<StorageReport>) => http.get(STORAGE, () => HttpResponse.json({ ...mockStorageReport(), ...change(mockStorageReport()) }));
const calm = (r: StorageReport) => r.stores.filter((s) => s.total_bytes !== null).map((s): StoreView => ({ ...s, level: undefined }));
const press = async (name: string | RegExp, role = "button") => fireEvent.click(await screen.findByRole(role, { name }));
const part = async (name: string) => within(await screen.findByRole("region", { name }));
const place = async (name: string) => within(await screen.findByRole("listitem", { name }));

describe("the answer on top", () => {
  it("says what will be full, when, and what that means", async () => {
    open();
    const top = await part("Needs attention");
    expect(top.getByRole("heading")).toHaveTextContent(/^The database will reach its limit between /);
    expect(top.getByText(/^11\.8 GB free\./)).toBeInTheDocument();
    fireEvent.click(top.getByRole("button", { name: "View largest tables" }));
    expect(screen.getByRole("region", { name: "Database tables by size" })).toHaveFocus();
    fireEvent.click(top.getByRole("button", { name: "Change limit" }));
    expect(went).toBe("/admin/settings/storage");
  });

  it("puts the worst first, and shows how it grew", async () => {
    open(report((r) => ({ stores: r.stores.map((s) => (s.store.startsWith("spool:mcp-data-platform-1") ? { ...s, level: "critical" as const, percent_used: 95, full_at_7d: null, full_at_30d: null } : s)) })));
    const top = await part("Needs attention");
    expect(top.getByRole("heading")).toHaveTextContent("Webhook buffer disk on mcp-data-platform-1 is 95% full");
    expect(top.getByText(/new webhooks are rejected\. One more location is nearly full\./)).toBeInTheDocument();
    expect(top.queryByRole("button", { name: "Change limit" })).toBeNull();
    fireEvent.click(top.getByRole("button", { name: "View growth" }));
    expect(await screen.findByRole("button", { name: "History of Webhook buffer disk on mcp-data-platform-1" })).toHaveAttribute("aria-expanded", "true");
  });

  it("says what a budget and the disks mean", async () => {
    open(report((r) => ({ stores: r.stores.map((s) => ({ ...s, level: s.kind === "seaweedfs" ? ("critical" as const) : s.capacity_from === "budget" ? ("warning" as const) : undefined })) })));
    const top = await part("Needs attention");
    expect(top.getByText(/new files cannot be saved\. 2 more locations are nearly full\./)).toBeInTheDocument();
    cleanup();
    open(report((r) => ({ stores: r.stores.map((s) => ({ ...s, level: s.store === "bucket:acme-portal-assets" ? ("warning" as const) : undefined })) })));
    expect((await part("Needs attention")).getByText(/Files can still be saved above the limit\./)).toBeInTheDocument();
  });

  it("says that nothing will be full, and what could not be read", async () => {
    open(report((r) => ({ stores: calm(r) })));
    const top = await part("Needs attention");
    expect(top.getByRole("heading")).toHaveTextContent("No measured location will be full in the next 30 days");
    expect(top.getByText(/One location could not be measured\./)).toBeInTheDocument();
    fireEvent.click(top.getByRole("link", { name: "Alert recipients" }));
    expect(went).toBe("/admin/settings/storage");
    cleanup();
    open(report((r) => ({ stores: calm(r), unread: [] })));
    expect((await part("Needs attention")).getByRole("heading")).toHaveTextContent("No location will be full in the next 30 days");
  });

  it("says that the day is not known without a limit", async () => {
    open(report((r) => ({ stores: r.stores.map((s) => ({ ...s, level: undefined, total_bytes: s.kind === "database" ? null : s.total_bytes ?? 1e15 })) })));
    expect((await part("Needs attention")).getByRole("heading")).toHaveTextContent("There is no estimate for when the database will be full");
    cleanup();
    open(report((r) => ({ stores: r.stores.map((s) => ({ ...s, level: undefined, total_bytes: s.kind === "database" ? null : s.total_bytes })) })));
    expect((await part("Needs attention")).getByRole("heading")).toHaveTextContent("There is no estimate for when 2 of 9 locations will be full");
  });

  it("says how long it was measured when that is too short", async () => {
    open(report((r) => ({ stores: calm(r).map((s) => ({ ...s, rate_7d_bytes_per_day: null, rate_30d_bytes_per_day: null, history_hours: 9 })) })));
    expect((await part("Needs attention")).getByText(/^Growth is calculated after 2 days of measurements\. So far: 9 hours\./)).toBeInTheDocument();
  });
});

describe("the places", () => {
  it("shows how full each one is, how it grows and when it is full", async () => {
    open();
    const database = await place("Database");
    expect(database.getByText("Nearly full")).toBeInTheDocument();
    expect(database.getByRole("meter", { name: "Space used: Database" })).toHaveAttribute("aria-valuenow", "76");
    expect(database.getByText("faster than in the last 30 days")).toBeInTheDocument();
    expect(database.getByText(/^Between /)).toBeInTheDocument();
    const shared = await place("Bucket acme-resources");
    expect(shared.getByText("Limited by the disks")).toBeInTheDocument();
    expect(shared.getByText(/2\.8 TB free on the disks/)).toBeInTheDocument();
    const fresh = await place("Bucket acme-maps");
    expect(fresh.getByText("Not available yet")).toBeInTheDocument();
    const buffer = await place("Webhook buffer disk on mcp-data-platform-0");
    expect(buffer.getByText("None")).toBeInTheDocument();
    expect(buffer.getByText("No growth")).toBeInTheDocument();
    expect(buffer.getByText(/^Webhooks waiting: 11\.7 KB of 1 GB/)).toBeInTheDocument();
  });

  it("says what could not be read, with the last numbers", async () => {
    open(report((r) => ({
      stores: r.stores.filter((s) => s.kind !== "seaweedfs").map((s) => (s.capacity_from === "seaweedfs" ? { ...s, total_bytes: null, percent_used: null } : s)),
      unread: [...r.unread, { store: "seaweedfs", kind: "seaweedfs", name: "SeaweedFS cluster", why: "no_answer", used_bytes: 1024 ** 4, total_bytes: null, at: new Date().toISOString() }],
    })));
    expect((await place("Webhook buffer disk on mcp-data-platform-2")).getByText(/^This server has not reported since .*30 GB of 100 GB\.$/)).toBeInTheDocument();
    const disks = await place("File storage disks");
    expect(disks.getByText("Not available")).toBeInTheDocument();
    expect(disks.getByText(/did not respond.*: 1 TB\.$/)).toBeInTheDocument();
    expect((await place("Bucket acme-resources")).getByText("The free disk space is not available now.")).toBeInTheDocument();
  });

  it("leads to the setting of a limit", async () => {
    open();
    await press("Set a limit", "link");
    expect(went).toBe("/admin/settings/storage");
  });

  it("shows how one grew, over a longer time too", async () => {
    const sent = open();
    await press("History of Database");
    expect(await screen.findByRole("heading", { name: "Growth" })).toBeInTheDocument();
    expect(screen.getByText(/ over the last 7 days, .* over the last 30 days\.$/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("radio", { name: "90 days" }));
    await waitFor(() => expect(sent.some((r) => r.path.includes("/history") && r.path.includes("days=90") && r.path.includes("step=day"))).toBe(true));
    await press("History of Database");
    expect(screen.queryByRole("heading", { name: "Growth" })).toBeNull();
  });

  it("shows the rest when asked", async () => {
    open();
    await press("Show all 9");
    expect(screen.getByRole("listitem", { name: "Webhook buffer disk on mcp-data-platform-1" })).toBeInTheDocument();
    await press("Show fewer");
  });
});

describe("what takes the room", () => {
  it("lists the tables, and finds one by what it holds", async () => {
    open();
    const tables = await part("Database tables by size");
    expect(await tables.findAllByRole("listitem")).toHaveLength(8);
    expect(tables.getAllByText("Database index")).toHaveLength(2);
    fireEvent.change(tables.getByLabelText("Search tables"), { target: { value: "automation runs" } });
    expect(tables.getAllByRole("listitem").map((li) => li.querySelector("code")?.textContent)).toEqual(["script_runs", "script_run_logs"]);
    fireEvent.change(tables.getByLabelText("Search tables"), { target: { value: "zzz" } });
    expect(tables.getByText("No tables match.")).toBeInTheDocument();
    fireEvent.change(tables.getByLabelText("Search tables"), { target: { value: "" } });
    fireEvent.click(tables.getByRole("button", { name: "Show all 13" }));
    expect(tables.getByText("API keys, 1 row")).toBeInTheDocument();
  });
});

describe("the files", () => {
  it("lists those that nothing uses, and more of them", async () => {
    open();
    expect(await screen.findByText(/Unused files are deleted after 1 day\./)).toBeInTheDocument();
    await press("1,204: Unused files, view list");
    const sheet = within(await screen.findByRole("dialog", { name: "Unused files" }));
    expect(await sheet.findByText("The list shows only the first 1,000 of 1,204.")).toBeInTheDocument();
    expect(sheet.getAllByRole("listitem")).toHaveLength(50);
    fireEvent.click(sheet.getByRole("button", { name: "Show more" }));
    await waitFor(() => expect(sheet.getAllByRole("listitem")).toHaveLength(100));
    fireEvent.change(sheet.getByLabelText("Search files"), { target: { value: "nowhere" } });
    expect(await sheet.findByText("No results.")).toBeInTheDocument();
  });

  it("opens an entry whose file is gone", async () => {
    open();
    await press("2: Missing files, view list");
    await press("Returns by region", "link");
    expect(went).toBe("/admin/assets/asset-1");
  });

  it("says what of an entry is missing, and does not open what is in the trash", async () => {
    open();
    await press("3: Missing files, view list");
    const sheet = within(await screen.findByRole("dialog"));
    expect((await sheet.findAllByText(/only its preview image is missing/))[2]).toHaveTextContent("in the trash");
    expect(sheet.getAllByRole("link")).toHaveLength(2);
  });

  it("says that the list could not be loaded, and tries again", async () => {
    open(http.get(`${STORAGE}/files/list`, () => problem(500, "no"), { once: true }));
    await press("2: Missing files, view list");
    const sheet = within(await screen.findByRole("dialog"));
    fireEvent.click(await sheet.findByRole("button", { name: "Try again" }));
    expect(await sheet.findByText("Returns by region")).toBeInTheDocument();
  });

  it("says that they were never counted, and that they are kept", async () => {
    open(report((r) => ({ last_scan: null, deletes_unused: false, buckets: r.buckets.map((b) => ({ ...b, unused: undefined, missing: undefined })) })));
    expect(await screen.findByText(/^The files have not been counted yet\..*deletion of unused files is turned off on this server\.$/)).toBeInTheDocument();
    expect(screen.getAllByText("Not counted").length).toBeGreaterThan(8);
  });

  it("says that there are none yet", async () => {
    open(report(() => ({ buckets: [] })));
    expect(await screen.findByText("No files are stored yet.")).toBeInTheDocument();
  });
});

describe("opening the page", () => {
  it("reads the numbers again when asked", async () => {
    const sent = open();
    await press("Refresh");
    await waitFor(() => expect(useToastState.getState().shown?.text).toBe("Values updated"));
    expect(sent.filter((r) => r.path === STORAGE)).toHaveLength(2);
  });

  it("says that the page cannot be loaded, and tries again", async () => {
    open(http.get(STORAGE, () => problem(500, "no"), { once: true }));
    await press("Try again");
    expect(await screen.findByText("Storage locations")).toBeInTheDocument();
  });

  it("says that a server without a database does not measure", async () => {
    localStorage.setItem("mock-persona", "no-database");
    open();
    expect(await screen.findByText("Storage is not measured on this server")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Storage settings" })).toBeNull();
  });

  it("says that nothing was measured yet", async () => {
    open(report(() => ({ stores: [], unread: [] })));
    expect(await screen.findByText("No measurements yet")).toBeInTheDocument();
  });
});

describe("the words", () => {
  const now = new Date(2026, 5, 1, 12).getTime();
  const full = (...days: number[]) => sayFull({ full: days.map((d) => new Date(now + d * DAY)) }, now);
  it("says when a place is full", () => {
    expect(full()).toBe("");
    expect(full(-1)).toBe("now");
    expect(full(10)).toBe("around June 11");
    expect(full(10, 10.4)).toBe("around June 11");
    expect(full(10, 20)).toBe("between June 11 and June 21");
    expect(full(10, 4000)).toBe("after June 11");
    expect(full(400)).toBe("in July 2027");
    expect(full(2000)).toBe("more than 3 years");
  });
  it("names purposes and pages it does not know", () => {
    expect(sayPurpose("something")).toBe("Other files");
    expect(entryPage("map", "1")).toBe("");
    expect(entryPage("site", "a/b")).toBe("/sites/a%2Fb");
  });
  it("leaves a day without a measurement empty", () => {
    const { values, moments } = byDay([{ at: new Date(2026, 4, 31, 23).toISOString(), used_bytes: 5, total_bytes: null }], 3, new Date(2026, 5, 1, 12));
    expect(values).toEqual([null, 5, null]);
    expect(moments.map((m) => m.missing)).toEqual([true, false, true]);
  });
});
