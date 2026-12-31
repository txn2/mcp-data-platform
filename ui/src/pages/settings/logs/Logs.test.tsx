import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { entries, logs, resetLogs, seedLogs } from "@/mocks/data/logStore";
import { handlers } from "@/mocks/handlers";
import { hushToast } from "@/lib/toast";
import { menu, press, said } from "@/test/projects";
import { renderAt, serve, type SentRequest } from "@/test/serve";
import { SettingsPage } from "../SettingsPage";

// Settings > Logbooks (#3712), against the mock portal.

const WAIT = { timeout: 5000 };
/** The name of the logbook, not of a field of it. */
const NAME = /^Name( \*)?$/;
let sent: SentRequest[];
const saves = () => sent.filter((r) => r.method !== "GET" && r.path.includes("/admin/logs"));
const box = (name: string | RegExp) => screen.findByRole("textbox", { name }, WAIT);
const fill = async (name: string | RegExp, value: string) => fireEvent.change(await box(name), { target: { value } });
const choose = async (label: string | RegExp, option: string | RegExp) => {
  fireEvent.click(await screen.findByRole("combobox", { name: label }));
  fireEvent.click(await screen.findByRole("option", { name: option }));
};
const field = (name: string) => within(screen.getByRole("group", { name: "Fields" })).getByRole("listitem", { name });

async function open(log?: string, ...first: HttpHandler[]) {
  sent = serve(...first, ...handlers);
  renderAt("/admin/settings/logs", (at) => <SettingsPage route={at.currentPath} onNavigate={at.onNavigate} />);
  await screen.findByRole("heading", { level: 1, name: "Logbooks" }, WAIT);
  if (log) fireEvent.click(await screen.findByRole("button", { name: log }, WAIT));
}

beforeEach(seedLogs);
afterEach(() => { cleanup(); hushToast(); resetLogs(); vi.unstubAllGlobals(); });

describe("the list of logbooks", () => {
  it("says what each holds, where it is and how many entries it has", async () => {
    await open();
    const row = (await screen.findByRole("button", { name: "Site visits" }, WAIT)).closest("tr")!;
    expect(row).toHaveTextContent("Trips to a store, with the distance and what they cost.");
    expect(row).toHaveTextContent("DistanceTravel costPhotos");
    expect(row).toHaveTextContent(/Work itemsSelected2$/);
  });

  it("explains itself where there is none, and offers no template", async () => {
    resetLogs();
    await open();
    expect(await screen.findByText("No logbooks yet", undefined, WAIT)).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "New logbook" })).toHaveLength(1);
    await press("New logbook");
    expect(await box("Name of field 1")).toHaveValue("");
    expect(await box(NAME)).toHaveValue("");
  });

  it("says so when it could not be read, and reads it again", async () => {
    let down = true;
    await open(undefined, http.get("/api/v1/admin/logs", () => (down ? HttpResponse.json({ detail: "the store is down" }, { status: 500 }) : undefined)));
    const again = await screen.findByRole("button", { name: "Try again" }, WAIT);
    expect(screen.queryByText("the store is down")).toBeNull();
    down = false;
    fireEvent.click(again);
    expect(await screen.findByRole("button", { name: "Time" }, WAIT)).toBeInTheDocument();
  });
});

describe("a logbook", () => {
  it("is set up from nothing, and its entry form is drawn beside it", async () => {
    await open();
    await press("New logbook");
    await fill(NAME, "Inspections");
    await fill("Name of field 1", "Rooms");
    await choose("Type of Rooms", "Whole number");
    fireEvent.click(within(field("Rooms")).getByRole("checkbox", { name: "Required" }));
    await press("Add field");
    await fill("Name of field 2", "Result");
    await choose("Type of Result", "Choice");
    await fill("Option 1", "Passed");
    await fill("Option 2", "Failed");
    await choose("Who sees Result", "Leads only");
    const preview = screen.getByRole("region", { name: "Entry form" });
    expect(preview).toHaveTextContent(/Rooms.*Result.*Day.*Person.*Note/);
    fireEvent.click(screen.getByRole("checkbox", { name: "Epics" }));
    await choose("Projects", "Selected by a Lead");
    await choose("Can record for others", "Every Member");
    await press("Save");
    await waitFor(() => expect(said()).toBe("Inspections saved"));
    expect(saves().map((r) => r.method)).toEqual(["POST"]);
    const { log } = saves()[0]!.body as { log: { fields: object[] } };
    expect(log).toMatchObject({ label: "Inspections", on: ["epic", "work_item"], every_project: false, others: "members", budget: null });
    expect(log.fields).toMatchObject([{ label: "Rooms", type: "whole_number", required: true, visibility: "readers" }, { label: "Result", type: "choice", visibility: "managers", options: [{ label: "Passed" }, { label: "Failed" }] }]);
    expect(await screen.findByRole("button", { name: "Inspections" })).toBeInTheDocument();
  });

  it("is not saved without a name, a field or something to be recorded on", async () => {
    await open();
    await press("New logbook");
    fireEvent.click(await screen.findByRole("checkbox", { name: "Work items" }));
    await press("Save");
    expect((await screen.findAllByText("Enter a name.")).length).toBeGreaterThan(1);
    expect(screen.getAllByText("Select at least one option.").length).toBeGreaterThan(0);
    await menu("More actions for field 1", /^Remove field 1/);
    await press("Save");
    expect((await screen.findAllByText("Add at least one field.")).length).toBeGreaterThan(0);
    expect(saves()).toEqual([]);
  });

  it("is compared with an attribute of the same type, once a field adds up", async () => {
    await open("Site visits");
    // A distance is a number, and hours are not.
    fireEvent.click(await screen.findByRole("combobox", { name: /^Budget/ }, WAIT));
    await screen.findByRole("option", { name: "None" });
    expect(screen.queryByRole("option", { name: /Hours budget/ })).toBeNull();
    fireEvent.click(screen.getByRole("option", { name: "None" }));
    await press("Settings › Logbooks");
    fireEvent.click(await screen.findByRole("button", { name: "Client contact" }));
    expect(await screen.findByText("Needs a field that adds up.")).toBeInTheDocument();
    await press("Settings › Logbooks");
    fireEvent.click(await screen.findByRole("button", { name: "Time" }));
    expect(await screen.findByRole("combobox", { name: /^Budget/ })).toHaveTextContent("Hours compared with “Hours budget”");
    await choose(/^Budget/, "None");
    await press("Save");
    await waitFor(() => expect(logs.find((l) => l.key === "time")!.budget).toBeNull());
  });

  it("asks before a field that entries hold is retired, which can be used again later", async () => {
    await open("Site visits");
    await menu("More actions for Distance", /^Remove Distance/);
    expect(await screen.findByRole("list", { name: "Retired fields" })).toHaveTextContent("Distance, on 2 entries");
    await press("Save");
    const asked = await screen.findByRole("dialog", { name: "Save these changes?" });
    expect(asked).toHaveTextContent("2 entries keep “Distance”. It can no longer be filled in.");
    expect(saves()).toEqual([]);
    fireEvent.click(within(asked).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(said()).toBe("Site visits saved"));
    expect(logs.find((l) => l.key === "visits")!.fields.find((f) => f.key === "distance")!.retired).toBe(true);

    fireEvent.click(await screen.findByRole("button", { name: "Site visits" }));
    await press("Use Distance again");
    expect(field("Distance")).toBeInTheDocument();
    // Its entries are numbers.
    expect(within(field("Distance")).queryByRole("combobox", { name: "Type of Distance" })).toBeNull();
    await press("Save");
    await waitFor(() => expect(logs.find((l) => l.key === "visits")!.fields.find((f) => f.key === "distance")!.retired).toBe(false));
  });

  it("puts its fields in another order", async () => {
    await open("Time");
    await menu("More actions for Activity", "Move up");
    await press("Save");
    await waitFor(() => expect(logs.find((l) => l.key === "time")!.fields.map((f) => f.key)).toEqual(["activity", "hours"]));
    // One made before v1.201.1 names no percentages: it is saved with those it has (#3738).
    expect((saves()[0]!.body as { log: { budget: object } }).log.budget).toEqual({ field: "hours", attribute: "work-budget.hours-budget", label: "Hours budget", tell: [80, 100] });
  });

  it("shows and keeps a percentage that an assistant set, and lets it go", async () => {
    logs.find((l) => l.key === "time")!.budget!.tell = [60, 100];
    await open("Time");
    const told = within(await screen.findByRole("group", { name: "Send a notification at" }));
    expect(told.getAllByRole<HTMLInputElement>("checkbox").map((c) => [c.closest("label")!.textContent, c.checked])).toEqual([["50%", false], ["60%", true], ["75%", false], ["80%", false], ["90%", false], ["100%", true]]);
    fireEvent.click(told.getByRole("checkbox", { name: "50%" }));
    await press("Save");
    await waitFor(() => expect(logs.find((l) => l.key === "time")!.budget!.tell).toEqual([50, 60, 100]));
    fireEvent.click(await screen.findByRole("button", { name: "Time" }));
    fireEvent.click(await screen.findByRole("checkbox", { name: "60%" }));
    expect(screen.getByRole("checkbox", { name: "60%" }), "it can be chosen again").not.toBeChecked();
    await press("Save");
    await waitFor(() => expect(logs.find((l) => l.key === "time")!.budget!.tell).toEqual([50, 100]));
  });

  it("asks before a name that looks like one in use is taken", async () => {
    await open();
    await press("New logbook");
    await fill(NAME, "Times");
    await fill("Name of field 1", "Text");
    await press("Save");
    const asked = await screen.findByRole("dialog", { name: "Use an existing name?" });
    expect(asked).toHaveTextContent("“Times” is similar to an existing name.");
    expect(asked).toHaveTextContent("Logbook");
    fireEvent.click(within(asked).getByRole("button", { name: "Add anyway" }));
    await waitFor(() => expect(said()).toBe("Times saved"));
    expect(saves().map((r) => (r.body as { new: boolean }).new)).toEqual([false, true]);
  });

  it("that the server refuses keeps what was typed, and says why", async () => {
    await open("Time", http.put("/api/v1/admin/logs/:log", () => HttpResponse.json({ detail: "a logbook has at most 40 fields" }, { status: 400 })));
    await fill(/^Description/, "Hours");
    await press("Save");
    expect(await screen.findByText(/a logbook has at most 40 fields/i)).toBeInTheDocument();
    expect(await box(/^Description/)).toHaveValue("Hours");
  });

  it("with entries is not deleted, and one without is after a question", async () => {
    await open("Time");
    await press("Delete…");
    const no = await screen.findByRole("dialog", { name: /^Time has \d+ entries$/ });
    expect(within(no).queryByRole("button", { name: "Delete logbook" })).toBeNull();
    fireEvent.keyDown(no, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await press("Settings › Logbooks");
    expect(entries.some((e) => e.log === "contact")).toBe(false);
    fireEvent.click(await screen.findByRole("button", { name: "Client contact" }));
    await press("Delete…");
    fireEvent.click(within(await screen.findByRole("dialog", { name: "Delete Client contact?" })).getByRole("button", { name: "Delete logbook" }));
    await waitFor(() => expect(said()).toBe("Client contact deleted"));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Client contact" })).toBeNull());
  });
});
