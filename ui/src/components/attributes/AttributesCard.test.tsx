import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { lastSent, serveAttributes } from "@/test/attributeHarness";
import type { AttributeCard, AttributeView } from "@/api/portal/hooks/attributes";
import { AttributesCard } from "./AttributesCard";

// The Attributes card (#3156, #3157) against the mock routes: what a manager
// edits, what a reader reads, and how a group comes and goes.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const show = (kind: Parameters<typeof AttributesCard>[0]["kind"], id: string, onNavigate = vi.fn()) => {
  signIn("admin@example.com", true);
  renderWithQuery(<AttributesCard kind={kind} id={id} onNavigate={onNavigate} />);
  return onNavigate;
};

const view = (over: Partial<AttributeView>): AttributeView => ({ key: "a", label: "A", type: "text", visibility: "readers", values: [], ...over });

/** serveCard answers one item's card as given, and a change with answer. */
const serveCard = (card: Partial<AttributeCard>, answer?: () => Response) =>
  serveAttributes(
    http.get("/api/v1/portal/item-attributes", () => HttpResponse.json({ groups: [], addable: [], can_write: false, can_manage: false, ...card })),
    ...(answer ? [http.patch("/api/v1/portal/item-attributes", answer)] : []),
  );

const open = (trigger: HTMLElement) => fireEvent.keyDown(trigger, { key: "Enter" });

describe("AttributesCard for someone who sets values", () => {
  it("edits each type in its own box and sends only what was touched", async () => {
    const sent = serveAttributes();
    show("project", "prj_web");
    const billing = await screen.findByLabelText("Billing code");
    expect(billing).toHaveValue("ACME-2042");
    expect(screen.getByLabelText("Initial engagement date")).toHaveAttribute("type", "date");
    fireEvent.change(billing, { target: { value: "ACME-2050" } });
    const group = screen.getByRole("region", { name: "Client project" });
    fireEvent.click(within(group).getByRole("button", { name: "Save" }));
    await within(group).findByText("Saved");
    expect(lastSent(sent, "PATCH")).toMatchObject({
      path: "/api/v1/portal/item-attributes?kind=project&id=prj_web",
      body: { attributes: { "client-project": { "billing-code": "ACME-2050" } } },
    });
  });

  it("keeps a label with each entry, adds one and takes one away", async () => {
    const sent = serveAttributes();
    show("project", "prj_web");
    const phones = await screen.findByTestId("attribute-phone");
    expect(within(phones).getAllByLabelText("Label for this phone numbers").map((i) => (i as HTMLInputElement).value)).toEqual(["Mobile", "Office"]);
    fireEvent.click(within(phones).getByRole("button", { name: "Remove Office" }));
    fireEvent.click(within(phones).getByRole("button", { name: "Add another" }));
    fireEvent.change(within(phones).getAllByLabelText("Label for this phone numbers")[1]!, { target: { value: "Desk" } });
    fireEvent.change(phones.querySelectorAll('input[type="tel"]')[1]!, { target: { value: "+1 310 555 0190" } });
    fireEvent.submit(phones.closest("form")!);
    await waitFor(() =>
      expect(lastSent(sent, "PATCH")?.body).toEqual({
        attributes: { "client-project": { phone: [{ value: "+1 310 555 0142", label: "Mobile" }, { value: "+1 310 555 0190", label: "Desk" }] } },
      }),
    );
  });

  it("says what is wrong beside the attribute a refusal is about", async () => {
    serveAttributes();
    show("project", "prj_web");
    const phones = await screen.findByTestId("attribute-phone");
    fireEvent.change(phones.querySelector('input[type="tel"]')!, { target: { value: "310 555" } });
    fireEvent.submit(phones.closest("form")!);
    expect(await within(phones).findByRole("alert")).toHaveTextContent("start with + and the country code");
    expect(phones.querySelector('input[type="tel"]')).toHaveValue("310 555");
  });

  it("flags a required attribute that is empty, and an option no longer offered", async () => {
    serveAttributes();
    show("project", "prj_report");
    const billing = await screen.findByTestId("attribute-billing-code");
    expect(billing).toHaveTextContent("Missing");
    expect(billing).toHaveTextContent("Required, and empty");
    cleanup();
    show("project", "prj_acme");
    const level = await screen.findByTestId("attribute-service-level");
    expect(level).toHaveTextContent("No longer offered. It stays until you choose another.");
    expect(within(level).getByRole("option", { name: "Gold (retired)" })).toBeInTheDocument();
  });

  it("marks a managers-only attribute and says who set a value last", async () => {
    serveAttributes();
    show("project", "prj_acme");
    const rate = await screen.findByTestId("attribute-rate");
    expect(within(rate).getByRole("img", { name: "Managers only" })).toBeInTheDocument();
    expect(within(rate).getByLabelText("Currency of Rate")).toHaveValue("USD");
    expect(rate).toHaveTextContent(/Managers only · .+, Dec 18/);
  });

  it("opens all work with a value, and names a person's details by id", async () => {
    serveAttributes();
    const onNavigate = show("project", "prj_acme");
    fireEvent.click(await screen.findByRole("button", { name: "All work with ACME-2041" }));
    expect(onNavigate).toHaveBeenCalledWith("/attributes/client-project/billing-code/ACME-2041");
    const contact = screen.getByTestId("attribute-client-contact");
    fireEvent.click(within(contact).getByRole("button", { name: /^All work with/ }));
    expect(onNavigate).toHaveBeenLastCalledWith(expect.stringMatching(/^\/attributes\/client-project\/client-contact\/atv_\d+$/));
  });
});

describe("AttributesCard's groups", () => {
  it("adds a group the item can take, and removes one with its values", async () => {
    const sent = serveAttributes();
    show("collection", "col_new");
    expect(await screen.findByText("No attribute groups on this collection.")).toBeInTheDocument();
    open(screen.getByRole("button", { name: "Add attribute group" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: /Review/ }));
    const group = await screen.findByRole("region", { name: "Review" });
    expect(lastSent(sent, "PATCH")?.body).toEqual({ add_group: "review" });

    fireEvent.change(within(group).getByLabelText("Hours to review"), { target: { value: "3" } });
    fireEvent.click(within(group).getByRole("button", { name: "Save" }));
    await within(group).findByText("Saved");
    fireEvent.click(within(group).getByRole("button", { name: "Remove group" }));
    const dialog = await screen.findByRole("dialog", { name: "Remove Review?" });
    expect(dialog).toHaveTextContent("Its values are kept, and adding the group again shows them.");
    fireEvent.click(within(dialog).getByLabelText("Clear its value too"));
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    expect(await screen.findByText("No attribute groups on this collection.")).toBeInTheDocument();
    expect(lastSent(sent, "PATCH")?.body).toEqual({ remove_group: "review", clear_values: true });
  });

  it("does not offer to remove a group that is on every project", async () => {
    serveAttributes();
    show("project", "prj_web");
    const every = await screen.findByRole("region", { name: "Client project" });
    expect(within(every).queryByRole("button", { name: "Remove group" })).toBeNull();
    expect(within(screen.getByRole("region", { name: "Project details" })).getByRole("button", { name: "Remove group" })).toBeInTheDocument();
  });

  it("says why a group could not be added", async () => {
    serveCard({ can_write: true, can_manage: true, addable: [{ key: "review", label: "Review", description: "" }] }, () => HttpResponse.json({ detail: "Review does not apply to sites" }, { status: 400 }));
    show("site", "acme-web");
    open(await screen.findByRole("button", { name: "Add attribute group" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Review" }));
    expect(await screen.findByText("Review can't be added")).toBeInTheDocument();
    expect(screen.getByText("Review does not apply to sites")).toBeInTheDocument();
  });

  it("points at Settings when no group is defined anywhere", async () => {
    serveAttributes(
      http.get("/api/v1/portal/attribute-groups", () => HttpResponse.json({ groups: [] })),
      http.get("/api/v1/portal/item-attributes", () => HttpResponse.json({ groups: [], addable: [], can_write: true, can_manage: true })),
    );
    show("site", "acme-web");
    expect(await screen.findByText("No attribute groups are defined yet. An administrator adds them in Settings.")).toBeInTheDocument();
  });
});

describe("AttributesCard for a reader", () => {
  it("lists the values with nothing to change, and mentions no managers-only attribute", async () => {
    serveAttributes();
    const onNavigate = show("asset", "ast_research");
    const group = await screen.findByRole("region", { name: "Client deliverable" });
    expect(group).toHaveTextContent("Billing code");
    expect(group).toHaveTextContent("Dec 11, 2026");
    expect(group).not.toHaveTextContent(/Margin|Managers|32/);
    expect(within(group).queryByRole("textbox")).toBeNull();
    expect(screen.queryByRole("button", { name: /Save|Remove group|Add attribute group/ })).toBeNull();
    fireEvent.click(within(group).getByRole("button", { name: "ACME-2041" }));
    expect(onNavigate).toHaveBeenCalledWith("/attributes/client-deliverable/billing-code/ACME-2041");
  });

  it("shows nothing at all when the item has nothing for them", async () => {
    const sent = serveCard({ groups: [{ key: "g", label: "Empty", held: 0, attributes: [] }] });
    show("site", "acme-web");
    await waitFor(() => expect(lastSent(sent, "GET", "item-attributes")).toBeDefined());
    expect(screen.queryByTestId("attributes-card")).toBeNull();
    expect(screen.queryByText("Empty")).toBeNull();
  });

  it("says a connection is one they cannot see, without its name", async () => {
    serveCard({ groups: [{ key: "g", label: "Data", held: 1, attributes: [view({ label: "Warehouse", type: "connection", values: [{ hidden: true }] })] }] });
    show("site", "acme-web");
    expect(await screen.findByText("A connection you cannot see")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
