import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { appData } from "@/mocks/data/appData";
import { findApp } from "@/mocks/data/apps";
import { act, at, begin, button, end, menu, open, OWNER, press, type } from "../testPage";

beforeEach(() => begin());
afterEach(end);

const window = () => screen.getByRole("dialog");
const values = (name: string) => appData.variables.shop!.find((v) => v.name === name)?.values;

describe("variables", () => {
  const PAGE = "/applications/app-shop/variables";

  it("are added with one value for all environments and another for one of them", async () => {
    const sent = open(PAGE);
    await press("Add a variable…");
    await screen.findByRole("dialog");
    type(/^Name/, "order limit");
    screen.getByLabelText(/^Name/).focus();
    fireEvent.blur(screen.getByLabelText(/^Name/));
    expect(await screen.findByText("A variable called ORDER_LIMIT already exists.")).toBeInTheDocument();
    type(/^Name/, "greeting");
    expect(screen.getByLabelText(/^Name/)).toHaveValue("GREETING");
    type(/^Text/, "Hello");
    fireEvent.click(within(window()).getByRole("combobox", { name: /^Value in prod/ }));
    fireEvent.click(await screen.findByRole("option", { name: "Another text" }));
    const prod = within(screen.getByRole("group", { name: "Value in prod" }));
    fireEvent.change(prod.getByLabelText(/^Text/), { target: { value: "Good morning" } });
    await act("Add variable");
    await waitFor(() => expect(values("GREETING")).toEqual({ "": "Hello", prod: "Good morning" }));
    expect(sent.find((s) => s.method === "PUT")?.body).toMatchObject({ new: true });
  });

  it("name a secret and never hold one", async () => {
    open(PAGE);
    expect(await screen.findByText("Secret supplier-api-key-test")).toBeInTheDocument();
    await menu("More actions for SUPPLIER_KEY", "Edit…");
    expect(await screen.findByRole("dialog", { name: "Edit SUPPLIER_KEY" })).toBeInTheDocument();
    expect(within(window()).getByRole("button", { name: /supplier-api-key-test/ })).toBeInTheDocument();
  });

  it("let an owner select from the secrets that person may use, and from no other", async () => {
    end();
    begin(OWNER, false);
    open(PAGE);
    await press("Add a variable…");
    await screen.findByRole("dialog");
    type(/^Name/, "crm key");
    fireEvent.click(screen.getByRole("radio", { name: /^A secret/ }));
    fireEvent.click(await screen.findByRole("combobox", { name: /^Secret/ }));
    expect(await screen.findByRole("option", { name: /crm-token.*It has no value yet/ })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /ledger-key/ })).toBeNull();
    fireEvent.click(screen.getByRole("option", { name: /crm-token/ }));
    await act("Add variable");
    await waitFor(() => expect(values("CRM_KEY")).toEqual({ "": "{{secret:crm-token}}" }));
  });

  it("are deleted after naming the automations that read them", async () => {
    open(PAGE);
    await menu("More actions for ORDER_LIMIT", "Delete…");
    expect(await screen.findByText(/2 automations read it and will get no value/)).toBeInTheDocument();
    expect(screen.getAllByText("Order intake API").length).toBeGreaterThan(0);
    await press("Delete variable");
    await waitFor(() => expect(values("ORDER_LIMIT")).toBeUndefined());
  });

  it("say which secret is gone", async () => {
    open("/applications/app-stock/variables");
    expect(await screen.findByText("The secret “scanner-key” was deleted.")).toBeInTheDocument();
  });

  it("are for the owner and administrators, and nothing is asked for anyone else", async () => {
    begin("lee.park@example.com", false);
    findApp("app-shop")!.application.owner_email = "sarah.chen@example.com";
    findApp("app-loyalty")!.application.owner_email = "emily.watson@example.com";
    const sent = open("/applications/app-loyalty/variables");
    expect(await screen.findByText("Only the owner and administrators can see the variables")).toBeInTheDocument();
    expect(sent.some((s) => s.path.includes("/variables"))).toBe(false);
  });
});

describe("secrets", () => {
  const PAGE = "/applications/app-shop/secrets";

  it("are listed without their values, and deleted after saying what fails then", async () => {
    open(PAGE);
    await menu("Actions for supplier-password", "Delete…");
    expect(await screen.findByText(/^The secret is deleted permanently\. Automations that use it for .* fail until .* enters it in the application again\.$/)).toBeInTheDocument();
    await press("Delete secret");
    await waitFor(() => expect(appData.secrets.shop!.map((s) => s.secret)).not.toContain("supplier-password"));
  });

  it("warn before a connection stops receiving them", async () => {
    const sent = open(PAGE);
    await press("Edit the connections");
    fireEvent.click(await within(await screen.findByRole("dialog")).findByRole("button", { name: "Remove supplier-api" }));
    expect(window()).toHaveTextContent("After you save, requests to supplier-api that use a secret of this application fail.");
    await act("Save");
    await waitFor(() => expect(appData.secretConnections.shop).toEqual([]));
    expect(sent.find((s) => s.method === "PUT")?.body).toEqual({ connections: [] });
    expect(await button("Select connections…")).toBeInTheDocument();
  });

  it("ask whose connections to keep when somebody saved first", async () => {
    const sent = open(PAGE);
    await press("Edit the connections");
    fireEvent.click(await within(await screen.findByRole("dialog")).findByRole("button", { name: "Remove supplier-api" }));
    appData.secretConnections.shop = ["supplier-api", "crm-api"];
    await act("Save");
    expect(await within(window()).findByText("supplier-api, crm-api")).toBeInTheDocument();
    expect(within(window()).getByRole("button", { name: "Save" })).toHaveAttribute("aria-disabled", "true");
    await act("Use their values");
    fireEvent.click(await within(window()).findByRole("button", { name: "Remove supplier-api" }));
    await act("Save");
    await waitFor(() => expect(appData.secretConnections.shop).toEqual(["crm-api"]));
    expect(sent.filter((s) => s.method === "PUT")).toHaveLength(2);
  });
});

describe("releases", () => {
  const PAGE = "/applications/app-shop/releases";

  it("show what goes out next, and what each one changed", async () => {
    open(PAGE);
    expect(await screen.findByText(/^\d+ changes? since release 15\. Release 16 goes to dev\./)).toBeInTheDocument();
    const last = (await screen.findByRole("heading", { name: "Release 14" })).closest("li")!;
    fireEvent.click(within(last).getByRole("button", { name: /^\d+ changes?$/ }));
    expect(await within(last).findByRole("list", { name: "Changes in release 14" })).toBeInTheDocument();
  });

  it("are found by number, and the address keeps what was looked for", async () => {
    open(`${PAGE}?q=11`);
    expect(await screen.findByRole("heading", { name: "Release 11" })).toBeInTheDocument();
    fireEvent.change(screen.getByRole("searchbox", { name: "Search releases" }), { target: { value: "nothing" } });
    await press("Clear the search");
    await waitFor(() => expect(at()).toBe(PAGE));
  });

  it("stay readable when what comes next cannot be read", async () => {
    open(PAGE, http.get("*/api/v1/portal/applications/:id/next-release", () => HttpResponse.json({ detail: "timeout" }, { status: 504 })));
    expect(await screen.findByText(/The changes since the last release/, undefined, { timeout: 9000 })).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Release 14" })).toBeInTheDocument();
  });
});
