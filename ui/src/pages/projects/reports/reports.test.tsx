import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { entries, seedLogs, turnLog } from "@/mocks/data/logStore";
import { WorkPage } from "@/pages/work/WorkPage";
import { button, endProjects, pick, press, said, serveProjects, showProjects } from "@/test/projects";
import { renderAt } from "@/test/serve";

// Reports over logbooks (#3714), on the Work page and on a project.

const API = "*/api/v1/portal";
const saved = vi.hoisted(() => ({ files: [] as { name: string; blob: Blob }[] }));
vi.mock("@/lib/download", async (whole) => ({ ...(await whole<object>()), saveBlob: (blob: Blob, name: string) => void saved.files.push({ blob, name }) }));

// Chrome answers a scroll with a promise.
beforeEach(() => { seedLogs(); saved.files = []; HTMLElement.prototype.scrollIntoView = () => Promise.resolve() as unknown as void; });
afterEach(() => { endProjects(); vi.unstubAllGlobals(); });

const open = (at: string, ...first: Parameters<typeof serveProjects>) => {
  const sent = serveProjects(...first);
  renderAt(at, (shown) => <WorkPage {...shown} />);
  return sent;
};
const asked = (sent: { path: string }[]) => { const all = sent.filter((r) => r.path.includes("/log-report?")); return new URLSearchParams(all[all.length - 1]!.path.split("?")[1]); };
const table = () => screen.findByRole("table");
const row = async (name: string | RegExp) => within(await table()).getByText(name).closest("tr")!;
const address = () => window.location.search + window.location.hash;

describe("a report", () => {
  it("adds up by person, with a total for all, and leads to the entries of each figure", async () => {
    open("/work?dates=all#reports");
    await row("Sarah Chen");
    const count = (who: string) => entries.filter((e) => e.log === "time" && e.person === who).length;
    const mine = within(await row("Sarah Chen")).getByRole("button");
    expect(mine).toHaveAccessibleName(new RegExp(`^Sarah Chen, total: .+, ${count("sarah.chen@example.com")} entries$`));
    // Somebody who left has only their address.
    expect(within(await row("omar.reyes@example.com")).getByRole("button")).toHaveTextContent("3h");
    fireEvent.click(mine);
    const behind = await screen.findByRole("region", { name: `Sarah Chen ${count("sarah.chen@example.com")} entries` });
    await waitFor(() => expect(within(behind).getAllByRole("row")).toHaveLength(count("sarah.chen@example.com") + 1));
    fireEvent.click(within(behind).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByRole("region", { name: /^Sarah Chen/ })).toBeNull());
    expect(await table(), "the report is still there").toBeInTheDocument();
  });

  it("has columns where they are chosen, and keeps every choice in the address", async () => {
    const sent = open("/work?dates=all#reports");
    await row("Sarah Chen");
    await pick("Columns", "Activity");
    await waitFor(() => expect(asked(sent).get("columns")).toBe("field:activity"));
    expect(await within(await table()).findByRole("columnheader", { name: "Build" })).toBeInTheDocument();
    expect(address()).toBe("?columns=field%3Aactivity&dates=all#reports");
    // One without entries is a dash, not a zero to press.
    expect(await row("omar.reyes@example.com")).toHaveTextContent("–");
    fireEvent.click(within(await row("All")).getByRole("button", { name: /^All, Build: / }));
    expect(await screen.findByRole("region", { name: /^Build \d+ entries$/ })).toBeInTheDocument();
    // What stands in the rows is no choice for the columns, and leaves them when it is chosen for the rows.
    await pick("Rows", "Activity");
    await waitFor(() => expect(address()).toBe("?rows=field%3Aactivity&dates=all#reports"));
  });

  it("copies a link that opens the same choices", async () => {
    const writeText = vi.fn((_: string) => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    open("/work?rows=project&dates=all#reports");
    await row("Northwind website");
    await press("Copy link");
    expect(writeText.mock.calls[0]![0]).toMatch(/\/work\?rows=project&dates=all#reports$/);
    await waitFor(() => expect(said()).toBe("Link copied"));
  });

  it("downloads the entries that are counted, for the same choices", async () => {
    const sent = open("/work?project=prj_web&dates=all#reports");
    await row("Sarah Chen");
    await press("Download CSV");
    await waitFor(() => expect(saved.files).toHaveLength(1));
    expect(saved.files[0]!.name).toMatch(/^Time /);
    const file = sent.find((r) => r.path.includes("/log-report.csv?"))!;
    expect(Object.fromEntries(new URLSearchParams(file.path.split("?")[1]))).toEqual({ log: "time", show: "hours", project: "prj_web" });
    expect((await saved.files[0]!.blob.text()).split("\r\n")[0]).toBe("Day,Person,Project,Number,Title,Hours,Hours (minutes),Activity,Note");
  });

  it("says why a file could not be downloaded", async () => {
    open("/work?dates=all#reports", http.get(`${API}/log-report.csv`, () => HttpResponse.json({ detail: "The connection to the store was lost." }, { status: 500 })));
    await row("Sarah Chen");
    await press("Download CSV");
    await waitFor(() => expect(said()).toMatch(/^The CSV could not be downloaded\./));
    expect(saved.files).toEqual([]);
    await waitFor(async () => expect(await button("Download CSV")).toBeEnabled());
  });

  it("of a logbook with nothing to add up counts its entries", async () => {
    entries.push({ ...entries[0]!, id: "ent_c", log: "contact", kind: "project", item: "prj_web", values: { kind: "call" } });
    turnLog("prj_web", "contact", true);
    open("/work?log=contact&dates=all#reports");
    expect(within(await row("Sarah Chen")).getByRole("button")).toHaveAccessibleName("Sarah Chen, total: 1, 1 entry");
    expect(screen.getByRole("combobox", { name: /^Show/ })).toHaveTextContent("Number of entries");
  });

  it("in two currencies shows one of them, and never their sum", async () => {
    const sent = open("/work?log=visits&show=cost&project=prj_web&dates=all#reports");
    const all = await row("All");
    expect(all).toHaveTextContent("60.50 EUR");
    await pick("Currency", "USD");
    await waitFor(async () => expect(await row("All")).toHaveTextContent("185.00 USD"));
    expect(asked(sent).get("currency")).toBe("USD");
    // The file is of the currency that is shown.
    await press("Download CSV");
    await waitFor(() => expect(saved.files).toHaveLength(1));
    expect(await saved.files[0]!.blob.text()).not.toContain("EUR");
  });

  it("in two currencies downloads the one it opened with", async () => {
    open("/work?log=visits&show=cost&project=prj_web&dates=all#reports");
    await row("All");
    await press("Download CSV");
    await waitFor(() => expect(saved.files).toHaveLength(1));
    const text = await saved.files[0]!.blob.text();
    expect(text).toContain("60.50,EUR");
    expect(text).not.toContain("USD");
  });

  it("by an attribute counts an item without it as its epic or project", async () => {
    const sent = open("/work?project=prj_web&dates=all#reports");
    await row("Sarah Chen");
    fireEvent.click(await screen.findByRole("combobox", { name: /^Rows/ }));
    const by = (await screen.findAllByRole("option")).map((o) => o.textContent);
    expect(by.slice(0, 6)).toEqual(["Person", "Project", "Epic", "Work item", "Month", "Activity"]);
    expect(by).toContain("Priority");
    fireEvent.click(screen.getByRole("option", { name: "Priority" }));
    await waitFor(() => expect(asked(sent).get("rows")).toMatch(/^attribute:\w+\.priority$/));
    await row("High");
  });

  it("that is too large says so in the server's words, and is one press from one that is not", async () => {
    const why = "this report has too many rows or columns to show; choose fewer days, a project, or something else to group by";
    open("/work?rows=work_item&columns=month&dates=all#reports", http.get(`${API}/log-report`, ({ request }) => (request.url.includes("rows=work_item") ? HttpResponse.json({ detail: why }, { status: 400 }) : undefined)));
    expect(await screen.findByText(/^This report has too many rows or columns to show/)).toBeInTheDocument();
    expect(screen.queryByText("This report is not available")).toBeNull();
    await press("Show it by person");
    await row("Sarah Chen");
    expect(address()).toBe("?dates=all#reports");
  });

  it.each([
    ["?log=time&show=salary&rows=person&dates=all", "The field it adds up", "?log=time&rows=person&dates=all"],
    ["?log=time&rows=field%3Asalary&dates=all", "The field or attribute of its rows", "?log=time&dates=all"],
    ["?log=work_items&columns=attribute%3Apay.grade&dates=all", "The field or attribute of its columns", "?log=work_items&dates=all"],
    ["?log=work_items&project=prj_none&dates=all", "The project it covers", "?log=work_items&dates=all"],
  ])("without something that is gone says which it is, and is shown without it: %s", async (at, what, then) => {
    open(`/work${at}#reports`);
    expect(await screen.findByText(`${what} no longer exists, or you do not have access to it.`)).toBeInTheDocument();
    expect(document.body, "what it was called is not said").not.toHaveTextContent(/salary|pay\.grade|prj_none/);
    await press("Show it without that");
    await row("Sarah Chen");
    expect(address()).toBe(`${then}#reports`);
  });

  it("starts with the choices of another logbook when that is chosen", async () => {
    open("/work?show=hours&columns=field%3Aactivity&dates=all#reports");
    await row("Sarah Chen");
    await pick("What", "Site visits");
    await waitFor(() => expect(address()).toBe("?log=visits&dates=all#reports"));
    expect(within(await row("All")).getByRole("button")).toHaveTextContent("35.5 miles");
  });

  it("over the work items counts those that are open, and leads to the items of each figure", async () => {
    const sent = open("/work#reports");
    await pick("What", "Work items");
    await waitFor(() => expect(address()).toBe("?log=work_items&dates=all#reports"));
    await row("Sarah Chen");
    expect(screen.getByRole("combobox", { name: /^Show/ })).toHaveTextContent("Number of items");
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    expect(Object.fromEntries(asked(sent))).toEqual({ log: "work_items", tz: zone });
    await pick("State", "Closed");
    await waitFor(() => expect(asked(sent).get("states")).toBe("closed"));
    expect(screen.getByRole("combobox", { name: /^Closed/ }), "the dates are of when it was closed").toHaveTextContent("All time");
    await pick("State", "Open and closed");
    await pick("Rows", "Department");
    await screen.findByRole("columnheader", { name: "Department" });
    const web = within(await row("Web")).getByRole("button");
    expect(web).toHaveAccessibleName(/^Web, total: (\d+), \1 work items?$/);
    fireEvent.click(web);
    const behind = await screen.findByRole("region", { name: /^Web \d+ work items?$/ });
    await waitFor(() => expect(within(behind).getAllByRole("link").length).toBe(Number(web.textContent)));
  });

  it("says so where nothing is recorded in those days", async () => {
    entries.length = 0;
    open("/work#reports");
    expect(await screen.findByText("No entries match")).toBeInTheDocument();
    expect(await button("Download CSV")).toBeDisabled();
  });

  it("of a link to something this reader does not have says that, and names nothing", async () => {
    open("/work?log=payroll&rows=field%3Asalary&dates=all#reports");
    expect(await screen.findByText("This report is not available")).toBeInTheDocument();
    expect(document.body).not.toHaveTextContent(/payroll|salary/);
    await press("Start with another report");
    await row("Sarah Chen");
    expect(address()).toBe("?dates=all#reports");
  });

  it("that failed can be asked for again", async () => {
    let down = true;
    open("/work?dates=all#reports", http.get(`${API}/log-report`, () => (down ? HttpResponse.json({ detail: "down" }, { status: 503 }) : undefined)));
    await screen.findByText("The report could not be loaded");
    down = false;
    await press("Try again");
    await row("Sarah Chen");
  });

  it("on a project has a logbook that was turned off, with what was recorded in it", async () => {
    turnLog("prj_web", "visits", false);
    serveProjects();
    showProjects("/projects/prj_web/reports?log=visits&dates=all");
    expect(await row("All")).toHaveTextContent("35.5 miles");
    fireEvent.click(await screen.findByRole("combobox", { name: /^What/ }));
    // Client contact is off here and has no entries.
    expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual(["Work items", "Time", "Site visits"]);
  });

  it("has its tab in view on a phone, on a project and on the Work page", async () => {
    // Tabs of 100 pixels in a row that is 250 wide.
    const place = (el: Element) => [...(el.parentElement?.children ?? [])].indexOf(el);
    vi.spyOn(HTMLElement.prototype, "offsetLeft", "get").mockImplementation(function (this: HTMLElement) { return place(this) * 100; });
    vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(100);
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(250);
    const inView = async () => {
      const tab = await screen.findByRole("tab", { name: "Reports", selected: true });
      const row = tab.closest<HTMLElement>("[role=tablist]")!;
      await waitFor(() => expect(row.scrollLeft).toBeLessThanOrEqual(tab.offsetLeft));
      expect(row.scrollLeft + 250).toBeGreaterThanOrEqual(tab.offsetLeft + 100);
      expect(row.scrollLeft, "it is not where the row starts").toBeGreaterThan(0);
    };
    serveProjects();
    showProjects("/projects/prj_web/reports?dates=all");
    await inView();
    cleanup();
    open("/work?dates=all#reports");
    await inView();
    vi.restoreAllMocks();
  });

  it("on a project covers that project, and has no choice of another", async () => {
    const sent = serveProjects();
    showProjects("/projects/prj_web/reports?dates=all");
    await row("Sarah Chen");
    expect(asked(sent).get("project")).toBe("prj_web");
    expect(screen.queryByRole("combobox", { name: /^Project/ })).toBeNull();
    expect(screen.getByRole("tab", { name: "Reports" })).toHaveAttribute("aria-selected", "true");
  });
});
