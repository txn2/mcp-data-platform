import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { findAutomation } from "@/mocks/data/automations/store";
import { chooseIn, press, said, sentTo, type, undo } from "@/test/doing";
import { asAnalyst, dialog, here, open, row, startWithMocks } from "../testAutomations";

startWithMocks();

const inDialog = async (name: string | RegExp, button: string | RegExp) => fireEvent.click(within(await dialog(name)).getByRole("button", { name: button }));

describe("the list of automations", () => {
  it("says what starts each one and how it went last time, and opens it by its name", async () => {
    open("/automations");
    expect(await row("Audience Export")).toHaveTextContent("When a form is sent, and 1 other way");
    expect(screen.getAllByRole("heading", { level: 1 }).map((h) => h.textContent)).toEqual(["Automations"]);
    fireEvent.click(screen.getByRole("link", { name: "Audience Export" }));
    expect(await screen.findByRole("heading", { level: 1, name: "Audience Export" })).toBeInTheDocument();
  });

  it("finds one by a word", async () => {
    open("/automations?q=refunds");
    expect(await row("Refunds and returns")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Audience Export" })).not.toBeInTheDocument();
  });

  it("runs one after it was asked, and shows the way to the values of one that needs them", async () => {
    const sent = open("/automations?q=region");
    await chooseIn("Actions for Sales by region", "Run now…");
    await inDialog("Run “Sales by region” now?", "Run now");
    await waitFor(() => expect(said()).toBe("“Sales by region” is running"));
    expect(sentTo(sent, "POST", /au-region\/run/)).toHaveLength(1);
  });

  it("says why it could not be loaded, and tries again", async () => {
    let down = true;
    open("/automations", http.get("/api/v1/portal/scripts/list", () => (down ? HttpResponse.json({ detail: "no database" }, { status: 503 }) : undefined)));
    const again = await screen.findByRole("button", { name: "Try again" }, { timeout: 8000 });
    down = false;
    fireEvent.click(again);
    expect(await row("Audience Export")).toBeInTheDocument();
  }, 12_000);

  it("offers no action that the server would refuse", async () => {
    asAnalyst();
    open("/automations?q=refunds&show=all");
    await row("Refunds and returns");
    fireEvent.keyDown(screen.getByRole("button", { name: "Actions for Refunds and returns" }), { key: "Enter" });
    expect(await screen.findByRole("menuitem", { name: /^Run now…/ })).toHaveAttribute("aria-disabled", "true");
  });
});

describe("a new automation", () => {
  it("needs a name that is free, and opens with its code", async () => {
    const sent = open("/automations");
    await press("New automation");
    await inDialog("New automation", "Create and open");
    expect(await screen.findByText("Enter a name.")).toBeInTheDocument();
    await type(/^Name/, "Stock of all stores");
    expect(await screen.findByText("stock-of-all-stores")).toBeInTheDocument();
    await inDialog("New automation", "Create and open");
    await waitFor(() => expect(said()).toBe("“Stock of all stores” is created"));
    expect(here()).toMatch(/^\/automations\/[^/]+\/source$/);
    expect(sentTo(sent, "POST", /\/scripts$/)[0]!.body).toMatchObject({ display_name: "Stock of all stores", start_with: "empty" });
  });

  it("keeps what was typed when somebody took the name a moment before", async () => {
    open("/automations");
    await press("New automation");
    await type(/^Name/, "Taken just now");
    await inDialog("New automation", "Create and open");
    expect(await screen.findByText("The automation was not created")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /^Name/ })).toHaveValue("Taken just now");
  });
});

describe("the schedules", () => {
  it("are paused, and go on again when that is taken back", async () => {
    const sent = open("/automations/schedules?as=list&q=orders");
    await chooseIn(/^Actions for Nightly Orders Load/, "Pause");
    await waitFor(() => expect(said()).toBe("The schedule of “Nightly Orders Load” is paused"));
    undo();
    await waitFor(() => expect(sentTo(sent, "POST", /bulk/).map((s) => (s.body as { action: string }).action)).toEqual(["disable", "enable"]));
  });

  it("are added for an automation that is chosen, with the values of each run", async () => {
    const sent = open("/automations/au-region/handlers");
    await chooseIn("Add handler…", /^Schedule/);
    await press("Add schedule");
    await waitFor(() => expect(said()).toMatch(/^Schedule added to “Sales by region”\. First run: /));
    const [made] = sentTo(sent, "POST", /au-region\/handlers$/);
    expect(made!.body).toMatchObject({ kind: "schedule" });
    const before = findAutomation("au-region")!.handlers.length;
    undo();
    await waitFor(() => expect(findAutomation("au-region")!.handlers.length).toBe(before - 1));
  });

  it("keep what was typed when somebody else saved first, and say what is different", async () => {
    const saved = { type: "urn:mcp-data-platform:problem:changed-since", detail: "this was changed since you opened it", changed_by: "kevin.wilson@example.com", changed_at: "2026-12-24T10:00:00Z" };
    open("/automations/au-shop/handlers?open=au-shop-h1", http.put("/api/v1/portal/handlers/au-shop-h1", () => HttpResponse.json(saved, { status: 409 })));
    fireEvent.click((await screen.findAllByRole("button", { name: "Change…" }))[0]!);
    await screen.findByRole("radiogroup", { name: /^Ends/ });
    const sheet = await dialog("Change the schedule");
    findAutomation("au-shop")!.handlers[0]!.cron_spec = "0 9 * * 2";
    fireEvent.click(within(sheet).getByRole("button", { name: "Save" }));
    const clash = (await within(sheet).findAllByRole("alert"))[0]!;
    expect(clash).toHaveTextContent(/kevin.wilson.* saved this/i);
    expect(clash).toHaveTextContent(/Schedule now.*Tuesdays at 9:00 AM/);
    expect(within(clash).getByRole("button", { name: "Use my values" })).toBeInTheDocument();
  });
});

describe("the runs", () => {
  it("open one run, with what to do about its failure", async () => {
    open("/automations/runs?f.result=failed&q=stock");
    const first = (await screen.findAllByRole("link", { name: /Stock/ }))[0]!;
    fireEvent.click(first);
    expect(await screen.findByRole("region", { name: "What happened" })).toBeInTheDocument();
    expect(here()).toMatch(/^\/automations\/[^/]+\/runs\/[^/?]+/);
  });
});
