import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { describe, expect, it } from "vitest";

import { findAutomation } from "@/mocks/data/automations/store";
import { choose, chooseIn, press, said, sentTo, type, undo } from "@/test/doing";
import { asAnalyst, dialog, open, startWithMocks } from "../testAutomations";

// What starts an automation, and what stops when it is taken away (#3409 to #3414).

startWithMocks();

const inDialog = async (name: string | RegExp, button: string | RegExp) => fireEvent.click(within(await dialog(name)).getByRole("button", { name: button }));
const onOff = (name: string) => screen.findByRole("switch", { name: `${name}, on or off` });

describe("turning a handler off", () => {
  it("says what stops, and turns it on again when that is taken back", async () => {
    const sent = open("/automations/au-refunds/handlers");
    fireEvent.click(await onOff("Mondays at 7:00 AM"));
    expect(await dialog("Turn off this schedule?")).toHaveTextContent("the automation does not start at its times until it is turned on again");
    await inDialog("Turn off this schedule?", "Turn off");
    await waitFor(() => expect(said()).toBe("The schedule of “Refunds and returns” is off"));
    expect(await onOff("Mondays at 7:00 AM")).not.toBeChecked();
    undo();
    await waitFor(async () => expect(await onOff("Mondays at 7:00 AM")).toBeChecked());
    expect(sentTo(sent, "POST", /bulk/)).toHaveLength(2);
  });

  it("warns that calls go through without a policy, and that data is shown without a transform", async () => {
    open("/automations/au-refunds/handlers");
    fireEvent.click((await screen.findAllByRole("switch", { name: "accept_return on “shop”, on or off" }))[0]!);
    expect(await dialog("Turn off this policy?")).toHaveTextContent("calls that it would stop or hold for approval go through");
    await inDialog("Turn off this policy?", "Cancel");
    fireEvent.click(await onOff("get_customer, list_customers, GET /orders/* on “shop”"));
    expect(await dialog("Turn off this transform?")).toHaveTextContent("people get the answers unchanged, also data that it would hide");
  });

  it("stays as it was when the server refuses, and says so", async () => {
    open("/automations/au-refunds/handlers", http.post("/api/v1/portal/handlers/bulk", () => HttpResponse.json({ detail: "No database." }, { status: 503 })), http.post("/api/v1/portal/scripts/handlers/bulk", () => HttpResponse.json({ detail: "No database." }, { status: 503 })));
    fireEvent.click(await onOff("Mondays at 7:00 AM"));
    await inDialog("Turn off this schedule?", "Turn off");
    expect(await within(await dialog("Turn off this schedule?")).findByRole("alert")).toBeInTheDocument();
    expect(findAutomation("au-refunds")!.handlers[0]!.enabled).toBe(true);
  });
});

it("deletes a handler after saying what stays, and puts it back", async () => {
  open("/automations/au-refunds/handlers");
  const before = findAutomation("au-refunds")!.handlers.length;
  await chooseIn("More actions for Each event of “supplier-prices”", "Delete the webhook…");
  expect(await dialog("Delete this webhook?")).toHaveTextContent("The source and its events are kept.");
  await inDialog("Delete this webhook?", "Delete the webhook");
  await waitFor(() => expect(said()).toBe("The webhook is deleted"));
  expect(findAutomation("au-refunds")!.handlers).toHaveLength(before - 1);
  undo();
  await waitFor(() => expect(findAutomation("au-refunds")!.handlers).toHaveLength(before));
});

describe("adding one", () => {
  it("takes the events of a source", async () => {
    const sent = open("/automations/au-region/handlers");
    await chooseIn("Add handler…", /^Webhook/);
    await press("Add webhook");
    expect(await screen.findByText("Select a source.")).toBeInTheDocument();
    await choose(/^Source/, /store-system/);
    await press("Add webhook");
    await waitFor(() => expect(said()).toBe("The webhook is added"));
    expect(sentTo(sent, "POST", /au-region\/handlers$/)[0]!.body).toMatchObject({ kind: "webhook", event_source: "store-system" });
  });

  it("offers a reader who is no administrator only what they may add, and says why not the rest", async () => {
    asAnalyst();
    findAutomation("au-region")!.owner = "lisa.chang@example.com";
    open("/automations/au-region/handlers");
    fireEvent.keyDown(await screen.findByRole("button", { name: "Add handler…" }), { key: "Enter" });
    expect(await screen.findByRole("menuitem", { name: /^Policy/ })).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByRole("menuitem", { name: /^Policy/ })).toHaveTextContent(/administrator/i);
    expect(screen.getByRole("menuitem", { name: /^Schedule/ })).not.toHaveAttribute("aria-disabled");
  });
});

describe("an endpoint of an application's owner", () => {
  const endpoint = (handler: string, auth_mode: string) => ({ handler, type: "endpoint", kind: "endpoint", enabled: true, endpoint: handler, auth_mode, methods: ["GET"], callers: ["*"], url: `https://data.example.com/endpoints/${handler}` });
  const offers = (allowed: boolean) => http.get("*/portal/scripts/au-region/handlers", () => HttpResponse.json({
    handlers: [endpoint("orders", "authenticated"), endpoint("prices", "public")],
    add: [{ kind: "endpoint", allowed, reason: allowed ? undefined : "An administrator adds an endpoint to a script that is not a form." }],
    asks_approval: "no", endpoint: { name: "region", is_form: false, runs_version: 3 }, sources: [], max_per_kind: 20, environments: ["development", "production"],
  }));
  const asOwner = () => { asAnalyst(); findAutomation("au-region")!.owner = "lisa.chang@example.com"; };

  it("is theirs for signed-in people, and an administrator's for everyone else", async () => {
    asOwner();
    open("/automations/au-region/handlers", offers(true));
    expect(await onOff("/endpoints/orders")).toBeEnabled();
    expect(await onOff("/endpoints/prices")).toBeDisabled();
    await chooseIn("Add handler…", /^Endpoint/);
    expect(await screen.findByRole("radio", { name: /^People who are signed in, and API keys/ })).toBeEnabled();
    for (const name of [/^Anyone, without a check.*Only an administrator/, /^Anyone, after a bot check.*Only an administrator/, /^People who are signed in to the application.*Only an administrator/])
      expect(screen.getByRole("radio", { name })).toBeDisabled();
  });

  it("is an administrator's while another environment runs the automation, and says when it is not", async () => {
    asOwner();
    open("/automations/au-region/handlers", offers(false));
    expect(await onOff("/endpoints/orders")).toBeDisabled();
    fireEvent.keyDown(await screen.findByRole("button", { name: "Add handler…" }), { key: "Enter" });
    expect(await screen.findByRole("menuitem", { name: /^Endpoint/ })).toHaveTextContent("The owner can when the automation is in an application of theirs and only its first environment runs it");
  });
});

describe("the approval of a form for everyone", () => {
  const approvals = (requests: object[]) => http.get("*/portal/approvals", () => HttpResponse.json({ requests }));
  const openToAll = async () => {
    await chooseIn("Add handler…", /^Form/);
    fireEvent.click(await screen.findByRole("radio", { name: /^Anyone, without a check/ }));
  };
  const publish = async () => {
    await type(/^Address/, "region-questions");
    await choose(/^Answers are kept in/, /store-database/);
    await press("Publish");
  };

  it("is not promised when an older version is approved already", async () => {
    const sent = open("/automations/au-region/handlers", approvals([{ purpose: "form_public", status: "approved", version: 7, created_at: "2026-12-01T12:00:00Z" }]));
    await openToAll();
    expect(await screen.findByText("Everyone gets version 7.")).toBeInTheDocument();
    expect(screen.queryByText(/you also approve/)).not.toBeInTheDocument();
    await publish();
    await waitFor(() => expect(said()).toBe("The form is published"));
    expect(sentTo(sent, "POST", /au-region\/handlers$/)[0]!.body).not.toHaveProperty("version");
  });

  it("is for the version that the release holds, and not for the newest one", async () => {
    const region = findAutomation("au-region")!;
    region.released = region.version - 1;
    const sent = open("/automations/au-region/handlers", approvals([{ purpose: "form_public", status: "approved", version: region.version, created_at: "2026-12-01T12:00:00Z" }]));
    await openToAll();
    expect(await screen.findByText(new RegExp(`you also approve version ${region.released} for everyone`))).toBeInTheDocument();
    expect(screen.getByText(new RegExp(`The application runs version ${region.released}\\. Version ${region.version} is newer`))).toBeInTheDocument();
    await publish();
    await waitFor(() => expect(sentTo(sent, "POST", /au-region\/handlers$/)[0]?.body).toMatchObject({ version: region.released }));
  });

  it("is not promised, and nothing is saved, while it is not known which version is approved", async () => {
    const sent = open("/automations/au-region/handlers", http.get("*/portal/approvals", () => HttpResponse.json({}, { status: 500 })));
    await openToAll();
    expect(await screen.findByRole("button", { name: /Try again/ }, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByText(/you also approve/)).not.toBeInTheDocument();
    await publish();
    expect(sentTo(sent, "POST", /au-region\/handlers$/)).toHaveLength(0);
  });
});

describe("a form that is open to everyone", () => {
  const approved = (...versions: number[]) => http.get("*/portal/approvals", () => HttpResponse.json({ requests: versions.map((version) => ({ purpose: "form_public", status: "approved", version, created_at: "2026-12-01T12:00:00Z" })) }));
  const hours = () => {
    const a = findAutomation("au-hours")!;
    a.version = 5;
    return a;
  };
  const openForm = (...first: HttpHandler[]) => (hours(), open("/automations/au-hours/handlers?open=au-hours-h1", http.get("*/portal/scripts/:id/handlers", () => HttpResponse.json(ofHours(hours().released))), ...first));
  const ofHours = (runs_version = 5) => ({
    handlers: [{ handler: "au-hours-h1", type: "form", kind: "endpoint", enabled: true, created_at: "2026-12-01T12:00:00Z", version: "1", endpoint: "holiday-hours", auth_mode: "public", methods: ["GET", "POST"], timeout_seconds: 5, rate_limit: 60, caller_rate_limit: 6 }],
    add: [], environments: [], endpoint: { name: "holiday-hours", is_form: true, runs_version },
  });

  it("says that no one can open it while no version is approved, as after an import", async () => {
    openForm(approved());
    expect(await screen.findByText("People who are not signed in cannot open the form yet.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Review version 5 and approve it" })).toBeInTheDocument();
  });

  it("goes on with the version of the release while a newer one is approved", async () => {
    hours().released = 4;
    openForm(approved(3, 5));
    expect(await screen.findByText("Version 5 is approved, but no release of the application holds it yet.")).toBeInTheDocument();
    expect(screen.getByText("People who are not signed in get version 3 until then.")).toBeInTheDocument();
  });

  it("offers the version of the release when only a newer one is approved", async () => {
    hours().released = 4;
    openForm(approved(5));
    expect(await screen.findByRole("button", { name: "Open version 4 to everyone…" })).toBeInTheDocument();
  });
});

it("says that the file it watched is gone", async () => {
  open("/automations/au-count/handlers");
  expect(await screen.findByText("Nothing starts this automation.")).toBeInTheDocument();
  expect(screen.getByText(/The resource it watched was deleted\./)).toBeInTheDocument();
});

it("warns that programs need the new address of an endpoint", async () => {
  open("/automations/au-refunds/handlers?open=au-refunds-h3");
  fireEvent.click((await screen.findAllByRole("button", { name: "Change…" }))[0]!);
  await type(/^Address/, "returns");
  expect(await screen.findByText("The old address stops working.")).toBeInTheDocument();
});

describe("a project event", () => {
  const of = (more: object) => http.get("*/portal/scripts/:id/handlers", () => HttpResponse.json({
    handlers: [{ handler: "ph-1", type: "project", kind: "project", enabled: true, created_at: "2026-12-01T12:00:00Z", version: "1", project: "prj_web", project_name: "Northwind website", events: ["state"], only_when: [{ what: "State", is: "Blocked" }], sub_projects: false, ...more }],
    add: [], environments: [],
  }));

  it("says why it stopped, though it is off", async () => {
    open("/automations/au-region/handlers?open=ph-1", of({ enabled: false, stopped: "Marcus Johnson no longer leads this project. A Lead can add it again." }));
    expect(await screen.findByText("It does not start the automation any more.")).toBeInTheDocument();
    expect(screen.getByText("Marcus Johnson no longer leads this project. A Lead can add it again.")).toBeInTheDocument();
  });

  it("says what happened and started no run", async () => {
    open("/automations/au-region/handlers?open=ph-1", of({ events_not_run: { count: 3, at: "2026-12-20T09:00:00Z", reason: "the project started 300 runs in the last hour, the most it may" } }));
    expect(await screen.findByText("3 events did not start it.")).toBeInTheDocument();
    expect(screen.getByText("The project started 300 runs in the last hour, the most it may.")).toBeInTheDocument();
  });
});
