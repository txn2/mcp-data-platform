import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";

import { sectionView } from "@/mocks/data/settingsStore";
import { handlers } from "@/mocks/handlers";
import { renderAt, serve, type SentRequest } from "@/test/serve";
import { SECTION_GROUPS, type SectionId } from "./sectionList";
import { SettingsPage } from "./SettingsPage";
import { SEARCH_WORDS } from "./searchWords";

const LABELS = SECTION_GROUPS.flatMap((g) => Object.entries(g.sections)) as [SectionId, string][];
const WAIT = { timeout: 5000 };

let sent: SentRequest[];

const open = (address: string) => renderAt(`/admin/settings/${address}`, (at) => <SettingsPage route={at.currentPath} onNavigate={at.onNavigate} />);
const heading = (name: string) => screen.findByRole("heading", { level: 1, name }, WAIT);
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole("button", { name }));
const saves = () => sent.filter((r) => r.method === "PUT");
/** What the request to a route said of the version it was read with. */
const versionOf = (path: string) => {
  const call = vi.mocked(fetch).mock.calls.find(([url, init]) => String(url).includes(path) && init?.method === "PUT");
  return new Headers(call?.[1]?.headers).get("If-Match");
};

beforeEach(() => { sent = serve(...handlers); });
afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.unstubAllGlobals();
});

describe("every section of Settings", () => {
  it.each(LABELS)("%s opens with its settings, and the search knows each of them", async (id, label) => {
    const { container } = open(id);
    await heading(label);
    const shown = () => [...container.querySelectorAll<HTMLElement>("[data-setting]")].map((e) => e.dataset.setting!);
    // A setting that is not there from the start says the way to it.
    const expected = SEARCH_WORDS[id].settings.filter((s) => !s.way);
    await waitFor(() => expect(expected.filter((s) => !shown().includes(s.id))).toEqual([]), WAIT);
    const named = (s: { id: string; label: string }) => container.querySelector(`[data-setting="${s.id}"]`)?.textContent?.includes(s.label);
    expect(expected.filter((s) => !named(s)).map((s) => s.label)).toEqual([]);
    const known = new Set(SEARCH_WORDS[id].settings.map((s) => s.id));
    expect(shown().filter((s) => !known.has(s))).toEqual([]);
    expect(screen.queryByText("These settings could not be loaded")).toBeNull();
  });
});

describe("a link to one setting (#3640)", () => {
  const at = () => window.location.pathname + window.location.hash;

  it("opens its section, puts the cursor there, and leads there again", async () => {
    const { container } = open("email#from");
    const setting = () => container.querySelector('[data-setting="from"]');
    await waitFor(() => expect(setting()?.contains(document.activeElement)).toBe(true), WAIT);
    await waitFor(() => expect(at()).toMatch(/\/admin\/settings\/email$/));
  });

  it("says the way to one that is not on the page yet", async () => {
    open("approvals-queue#cooldown_hours");
    await heading("Approvals");
    const here = () => document.querySelector('[data-setting="cooldown_hours"]')?.contains(document.activeElement) || screen.queryByText(/^Shown when “Send reminders/) !== null;
    await waitFor(() => expect(here()).toBe(true), WAIT);
  });

  it("opens the section for a setting that there is not", async () => {
    open("email#nothing");
    await heading("Email");
    await waitFor(() => expect(at()).toMatch(/\/admin\/settings\/email$/));
  });
});

// Logs have a route of their own, whose failure is tested with them (logs/Logs.test.tsx).
const READ_AS_SECTION = LABELS.filter(([id]) => id !== "logs");

describe("a section that could not be read", () => {
  it.each(READ_AS_SECTION)("%s says so and offers nothing to save over what is there", async (id, label) => {
    sent = serve(http.get("/api/v1/admin/settings/sections/:id", () => HttpResponse.json({ detail: "the store is down" }, { status: 500 })), ...handlers);
    open(id);
    await heading(label);
    expect(await screen.findByRole("button", { name: "Try again" }, WAIT)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(screen.queryByText("the store is down")).toBeNull();
  });
});

describe("a section that this platform runs without", () => {
  const how = "Contact the server administrator to turn it on.";
  // References comes from the platform itself: it is never off, and says on its own cards where it is changed.
  it.each(READ_AS_SECTION.filter(([id]) => id !== "references"))("%s says why, with no settings to draw", async (id, label) => {
    sent = serve(http.get("/api/v1/admin/settings/sections/:id", () => HttpResponse.json({ id, name: label, version: "0", can_save: false, why_not: `This feature is turned off. ${how}`, settings: {}, sources: {}, usual: {} })), ...handlers);
    open(id);
    await heading(label);
    expect(await screen.findByText(how, { exact: false }, WAIT)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
  });
});

describe("a platform where nothing was ever set", () => {
  it.each(LABELS)("%s opens all the same", async (id, label) => {
    const { container } = open(`${id}?mock=fresh`);
    await heading(label);
    await waitFor(() => expect(container.querySelector("main, [data-slot=settings-section]")).not.toBeNull(), WAIT);
    await waitFor(() => expect(screen.queryByText("Loading")).toBeNull(), WAIT);
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });
});

describe("finding a setting", () => {
  it("goes to it by a word that is not its name", async () => {
    open("resources");
    await heading("Resources");
    fireEvent.change(screen.getAllByRole("searchbox", { name: "Search settings" })[0]!, { target: { value: "smtp host" } });
    const found = await screen.findAllByRole("link", { name: /Server/ });
    fireEvent.click(found[0]!);
    await heading("Email");
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("textbox", { name: /^Server/ })), WAIT);
  });

  it("says so when an address names no section", async () => {
    open("nothing-here");
    await heading("This settings page does not exist");
    press("Open Email");
    await heading("Email");
  });
});

describe("saving a section", () => {
  const box = (name: RegExp) => screen.findByRole("textbox", { name }, WAIT);

  it("sends the version it was read with, and says what was saved", async () => {
    open("resources");
    fireEvent.change(await box(/Files in an archive/), { target: { value: "500" } });
    expect(await screen.findByText("Changed: Files in an archive")).toBeTruthy();
    press("Save");
    expect(await screen.findByText("Saved: Files in an archive", undefined, WAIT)).toBeTruthy();
    expect(saves()).toHaveLength(1);
    expect(versionOf("/settings/resources")).toContain("7");
  });

  it("does not save a value that cannot be, and leaves it in its field", async () => {
    open("access-requests");
    const days = await box(/Requests expire after/);
    fireEvent.change(days, { target: { value: "900" } });
    press("Save");
    expect((await screen.findAllByText(/Requests expire after can be/)).length).toBeGreaterThan(0);
    expect((days as HTMLInputElement).value).toBe("900");
    expect(saves()).toEqual([]);
  });

  it("asks before something that many people notice, and does nothing when that is not wanted", async () => {
    open("file-scanner");
    fireEvent.click(await screen.findByRole("switch", { name: "Scan uploaded files" }, WAIT));
    press("Save");
    let question = await screen.findByRole("dialog", { name: "Turn off virus scanning?" });
    fireEvent.click(within(question).getByRole("button", { name: "Keep editing" }));
    expect(saves()).toEqual([]);
    press("Save");
    question = await screen.findByRole("dialog", { name: "Turn off virus scanning?" });
    fireEvent.click(within(question).getByRole("button", { name: "Turn off" }));
    await waitFor(() => expect(saves()).toHaveLength(1), WAIT);
    expect(saves()[0]?.body).toMatchObject({ enabled: false });
  });

  it("keeps what was typed when the server refuses it", async () => {
    open("access-requests?mock=refused");
    const days = await box(/Requests expire after/);
    fireEvent.change(days, { target: { value: "20" } });
    press("Save");
    expect(await screen.findByText(/Your changes could not be saved: One of the values is not valid\. Your entries are kept\./, undefined, WAIT)).toBeTruthy();
    expect((days as HTMLInputElement).value).toBe("20");
    expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
  });

  it("shows what someone else saved meanwhile, and saves over it only when that was chosen", async () => {
    open("knowledge-review?mock=clash");
    fireEvent.change(await box(/Number of suggestions waiting/), { target: { value: "40" } });
    press("Save");
    const mine = await screen.findByRole("button", { name: /Keep my value/ }, WAIT);
    expect(screen.getByText(/Lisa Chang saved this section|lisa.chang@example.com saved this section/)).toBeTruthy();
    fireEvent.click(mine);
    press("Save");
    await waitFor(() => expect(saves()).toHaveLength(2), WAIT);
    expect(saves()[1]?.body).toMatchObject({ pending_threshold: 40 });
  });

  it("asks before it leaves something that is not saved", async () => {
    open("access-requests");
    fireEvent.change(await box(/Requests expire after/), { target: { value: "21" } });
    fireEvent.click(screen.getAllByRole("link", { name: "Sites" })[0]!);
    const question = await screen.findByRole("dialog", { name: "Save your changes to Access requests?" });
    fireEvent.click(within(question).getByRole("button", { name: "Leave without saving" }));
    await heading("Sites");
    expect(saves()).toEqual([]);
  });

  it("offers no field that does nothing, and says why", async () => {
    localStorage.setItem("mock-persona", "no-database");
    open("resources");
    expect(await screen.findByText("Settings cannot be changed because this platform has no database.", undefined, WAIT)).toBeTruthy();
    expect(screen.queryByRole("textbox", { name: /Files in an archive/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(screen.getAllByText(/Set in the server configuration file/).length).toBeGreaterThan(0);
  });
});

describe("an alert of the version before (v1.201.0)", () => {
  it("shows the two periods it does not answer with as they start, and saves them so", async () => {
    const view = structuredClone(sectionView("approvals-queue")!) as { settings: Record<string, unknown>; usual: Record<string, unknown>; sources: Record<string, unknown> };
    for (const part of [view.settings, view.usual, view.sources]) { delete part["remind_person_days"]; delete part["show_others_days"]; }
    sent = serve(http.get("*/api/v1/admin/settings/sections/approvals-queue", () => HttpResponse.json(view)), ...handlers);
    open("approvals-queue");
    expect(await screen.findByRole("textbox", { name: /^Remind them after/ }, WAIT)).toHaveValue("2");
    expect(screen.getByRole("textbox", { name: /^Show to all administrators after/ })).toHaveValue("5");
    expect(screen.getByRole("button", { name: "Save" }), "nothing is changed by that").toHaveAttribute("aria-disabled", "true");
    fireEvent.change(screen.getByRole("textbox", { name: /^Number of requests waiting/ }), { target: { value: "9" } });
    press("Save");
    await waitFor(() => expect(saves()).toHaveLength(1));
    expect(saves()[0]!.body).toMatchObject({ pending_threshold: 9, remind_person_days: 2, show_others_days: 5 });
  });
});

describe("who an alert tells", () => {
  it("says that nobody is told, and sends no test then", async () => {
    open("api-changes?mock=nobody");
    const now = await screen.findByRole("region", { name: "Current recipients" }, WAIT);
    expect(await within(now).findByText("None.")).toBeTruthy();
    expect(within(now).queryByRole("button", { name: "Send a test" })).toBeNull();
  });

  it("sends the alert to everybody who is saved, and says who got it", async () => {
    open("run-failures");
    fireEvent.click(await screen.findByRole("button", { name: "Send a test" }, WAIT));
    expect(await screen.findByText("Sent to 1 channel, marked as a test.", undefined, WAIT)).toBeTruthy();
    expect(sent.some((r) => r.method === "POST" && r.path.endsWith("/settings/sections/run-failures/test"))).toBe(true);
  });
});

describe("the settings of sites", () => {
  const field = (name: string) => screen.findByRole("textbox", { name }, WAIT);

  it("shows the instructions as the server fills them in, and saves them", async () => {
    open("sites");
    const text = await field("Custom domain instructions");
    fireEvent.change(text, { target: { value: "Point {{domain}} here" } });
    const preview = screen.getByRole("region", { name: "Preview" });
    await waitFor(() => expect(preview.textContent).toContain("Point shop.example.com here"), WAIT);
    press("Save");
    await waitFor(() => expect(saves()[0]?.body).toMatchObject({ dns_instructions: "Point {{domain}} here" }), WAIT);
  });

  it("does not save instructions that are too long or name a word nobody fills in", async () => {
    open("sites");
    const text = await field("Custom domain instructions");
    for (const [value, says] of [["x".repeat(4001), /4,000/], ["Point {{nmae}} here", /Unknown placeholder: \{\{nmae\}\}/]] as const) {
      fireEvent.change(text, { target: { value } });
      press("Save");
      expect((await screen.findAllByText(says, undefined, WAIT)).length).toBeGreaterThan(0);
    }
    expect(saves()).toEqual([]);
  });

  it.each([
    ["pages.nocert.example.com", /could not be checked because there is no valid certificate/, false],
    ["pages.another.example.com", /but another server responds/, true],
  ])("says of %s what the portal found there, and can look again", async (domain, says, wrong) => {
    open("sites");
    fireEvent.change(await field("Pages domain"), { target: { value: domain } });
    expect(await screen.findByText(says, undefined, WAIT)).toBeTruthy();
    expect(screen.queryByText(/Sites cannot be opened there until/) !== null).toBe(wrong);
    expect(screen.getByRole("button", { name: "Check again" })).toBeTruthy();
  });

  it.each([["Edge.Example.org.", "edge.example.org"], ["", ""]])("saves “%s” as the name that domains point to", async (typed, sent) => {
    open("sites");
    const name = await field("CNAME target for custom domains");
    fireEvent.change(name, { target: { value: typed } });
    fireEvent.blur(name);
    press("Save");
    await waitFor(() => expect(saves()[0]?.body).toMatchObject({ domain_target: sent }), WAIT);
  });

  it.each(["203.0.113.10", "*.example.net", "edge"])("does not take %s as that name", async (typed) => {
    open("sites");
    fireEvent.change(await field("CNAME target for custom domains"), { target: { value: typed } });
    press("Save");
    expect((await screen.findAllByText(/Enter a host name, such as edge\.example\.net/, undefined, WAIT)).length).toBeGreaterThan(0);
    expect(saves()).toEqual([]);
  });

  it("clears the instructions", async () => {
    open("sites");
    fireEvent.change(await field("Custom domain instructions"), { target: { value: "" } });
    press("Save");
    await waitFor(() => expect(saves()[0]?.body).toMatchObject({ dns_instructions: "" }), WAIT);
  });
});

it("shows an address that is not ready yet as waiting, with what the automation said and since when", async () => {
  open("integrations");
  const row = await screen.findByRole("listitem", { name: "example.com" }, WAIT);
  expect(row).toHaveTextContent(/WaitingWaiting for the certificateWaiting since \d+ min ago/);
});

describe("approving the automation that does the site routing", () => {
  const box = () => screen.findByRole("checkbox", { name: /Approve this version/ }, WAIT);
  async function choose() {
    fireEvent.click(await screen.findByRole("button", { name: "Choose automation" }, WAIT));
    fireEvent.click(await screen.findByRole("combobox", { name: /^Automation/ }, WAIT));
    fireEvent.click(await screen.findByRole("option", { name: /Nightly Orders Load/ }, WAIT));
    await waitFor(async () => expect((await box() as HTMLInputElement).disabled).toBe(false), WAIT);
  }

  it("sends the version whose code was read", async () => {
    open("integrations?mock=free");
    await choose();
    fireEvent.click(await box());
    press("Use automation");
    await waitFor(() => expect(saves()[0]?.body).toMatchObject({ script_id: "script-005", approve: true, version: 4 }), WAIT);
  });

  it("shows what a newer version changed, and does not approve it until that is said for it too", async () => {
    open("integrations?mock=free,newer");
    await choose();
    fireEvent.click(await box());
    press("Use automation");
    expect(await screen.findByText("Version 5 is not approved yet", undefined, WAIT)).toBeTruthy();
    expect(await screen.findByRole("heading", { name: "Changes in version 5" }, WAIT)).toBeTruthy();
    expect(await screen.findByText(/Version 5 was saved after version 4, which you reviewed/, undefined, WAIT)).toBeTruthy();
    expect((await box() as HTMLInputElement).checked).toBe(false);
    press("Use automation");
    expect(saves()).toHaveLength(1);
    fireEvent.click(await box());
    press("Use automation");
    await waitFor(() => expect(saves()[1]?.body).toMatchObject({ approve: true, version: 5 }), WAIT);
  });
});
