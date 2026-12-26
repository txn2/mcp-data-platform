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
const edit = async (group: string) => {
  fireEvent.click(await screen.findByRole("button", { name: `Edit ${group}` }));
  return within(await screen.findByRole("dialog", { name: group }));
};
const save = () => fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Save" }));

describe("AttributesCard for someone who sets values", () => {
  it("reads as facts, and sends only what was touched", async () => {
    const sent = serveAttributes();
    show("project", "prj_web");
    expect(await screen.findByRole("region", { name: /^Client project/ })).toHaveTextContent("ACME-2042");
    expect(screen.queryByRole("textbox")).toBeNull();
    const form = await edit("Client project");
    const billing = form.getByRole("textbox", { name: "Billing code" });
    expect(billing).toHaveValue("ACME-2042");
    expect(form.getByLabelText("Initial engagement date")).toHaveAttribute("type", "date");
    fireEvent.change(billing, { target: { value: "ACME-2050" } });
    save();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(lastSent(sent, "PATCH")).toMatchObject({ path: "/api/v1/portal/item-attributes?kind=project&id=prj_web", body: { attributes: { "client-project": { "billing-code": "ACME-2050" } } } });
    expect(await screen.findByText("ACME-2050")).toBeInTheDocument();
  });

  it("sends nothing when nothing was changed", async () => {
    const sent = serveAttributes();
    show("project", "prj_web");
    await edit("Client project");
    save();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(lastSent(sent, "PATCH")).toBeUndefined();
  });

  it("puts a refusal beside the attribute it is about, and keeps what was typed", async () => {
    serveAttributes();
    show("project", "prj_web");
    const form = await edit("Client project");
    const phone = form.getByDisplayValue("+1 310 555 0142");
    fireEvent.change(phone, { target: { value: "310 555" } });
    save();
    expect(await form.findByText(/Enter a phone number with the country code, such as \+1 312 555 0142\./)).toBeInTheDocument();
    expect(phone).toHaveValue("310 555");
  });

  it("says who changed the same value meanwhile, and saves over it only when asked again", async () => {
    let theirs = false;
    const answer = (text: string, version: string) => ({ groups: [{ key: "g", label: "Data", held: 1, attributes: [view({ key: "code", label: "Code", values: [{ id: "1", value: text, text }] })] }], addable: [], can_write: true, can_manage: false, version });
    const sent = serveAttributes(
      http.get("/api/v1/portal/item-attributes", () => HttpResponse.json(theirs ? answer("Theirs", "2") : answer("Old", "1"))),
      http.patch("/api/v1/portal/item-attributes", () => {
        if (theirs) return HttpResponse.json(answer("Mine", "3"));
        theirs = true;
        return HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", status: 409, title: "Changed", detail: "Changed.", changed_by: "lisa.chang@example.com", changed_at: "2026-12-24T09:00:00Z" }, { status: 409 });
      }),
    );
    show("site", "acme-web");
    const form = await edit("Data");
    fireEvent.change(form.getByRole("textbox", { name: /^Code/ }), { target: { value: "Mine" } });
    save();
    expect(await form.findByText(/changed this while you were editing\. The current value is “Theirs”/)).toBeInTheDocument();
    expect(form.getByRole("textbox", { name: /^Code/ })).toHaveValue("Mine");
    save();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(sent.filter((r) => r.method === "PATCH")).toHaveLength(2);
  });

  it("says what is needed and empty, and what is no longer offered", async () => {
    serveAttributes();
    show("project", "prj_report");
    expect(await screen.findByRole("button", { name: "Fill it in: Billing code" })).toBeInTheDocument();
    cleanup();
    show("project", "prj_acme");
    expect(await screen.findByText(/This option is no longer available\. It is kept until you select another one\./)).toBeInTheDocument();
  });

  it("opens everything with a value, and names a person's details by id", async () => {
    serveAttributes();
    const onNavigate = show("project", "prj_acme");
    fireEvent.click(await screen.findByRole("link", { name: "Show all items with this value: ACME-2041" }));
    expect(onNavigate).toHaveBeenCalledWith("/attributes/client-project/billing-code/ACME-2041");
    const paths = screen.getAllByRole("link", { name: /^Show all items with/ }).map((a) => a.getAttribute("href"));
    expect(paths).toContainEqual(expect.stringMatching(/\/attributes\/client-project\/client-contact\/atv_\d+$/));
  });
});

describe("AttributesCard's groups", () => {
  it("adds a group that fits, and removes one with its values", async () => {
    const sent = serveAttributes();
    show("collection", "col_new");
    expect(await screen.findByText("No attributes yet")).toBeInTheDocument();
    open(screen.getByRole("button", { name: "Add attribute group" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: /Review/ }));
    await waitFor(() => expect(lastSent(sent, "PATCH")?.body).toEqual({ add_group: "review" }));
    const form = await edit("Review");
    fireEvent.change(form.getByRole("textbox", { name: "Hours to review" }), { target: { value: "3" } });
    save();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    open(screen.getByRole("button", { name: "More actions for Review" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Remove group…" }));
    const sure = within(await screen.findByRole("dialog", { name: "Remove “Review”?" }));
    expect(sure.getByText(/Its 1 value is kept/)).toBeInTheDocument();
    fireEvent.click(sure.getByRole("checkbox", { name: /^Also delete its value/ }));
    fireEvent.click(sure.getByRole("button", { name: "Remove" }));
    expect(await screen.findByText("No attributes yet")).toBeInTheDocument();
    expect(lastSent(sent, "PATCH")?.body).toEqual({ remove_group: "review", clear_values: true });
  });

  it("says why a group that is on every project stays", async () => {
    serveAttributes();
    show("project", "prj_web");
    open(await screen.findByRole("button", { name: "More actions for Client project" }));
    expect(await screen.findByRole("menuitem", { name: /Remove group….*Required on every project by an administrator/ })).toHaveAttribute("aria-disabled", "true");
  });

  it("points at Settings when no group is set up anywhere", async () => {
    serveAttributes(
      http.get("/api/v1/portal/attribute-groups", () => HttpResponse.json({ groups: [] })),
      http.get("/api/v1/portal/item-attributes", () => HttpResponse.json({ groups: [], addable: [], can_write: true, can_manage: true })),
    );
    show("site", "acme-web");
    expect(await screen.findByText(/Attributes add information, such as a phase or a billing code\. An administrator can set them up in Settings\./)).toBeInTheDocument();
  });
});

describe("AttributesCard for a reader", () => {
  it("lists the values with nothing to change, and mentions no managers-only attribute", async () => {
    serveAttributes();
    const onNavigate = show("asset", "ast_research");
    const group = await screen.findByRole("region", { name: "Client deliverable" });
    expect(group).toHaveTextContent("Billing code");
    expect(group).not.toHaveTextContent(/Margin|Managers|32/);
    expect(screen.queryByRole("button", { name: /^Edit|^Change|^More for|^Add/ })).toBeNull();
    fireEvent.click(within(group).getByRole("link", { name: "Show all items with this value: ACME-2041" }));
    expect(onNavigate).toHaveBeenCalledWith("/attributes/client-deliverable/billing-code/ACME-2041");
  });

  it("shows nothing at all when the item has nothing for them", async () => {
    const sent = serveCard({ groups: [{ key: "g", label: "Empty", held: 0, attributes: [] }] });
    show("site", "acme-web");
    await waitFor(() => expect(lastSent(sent, "GET", "item-attributes")).toBeDefined());
    await waitFor(() => expect(screen.queryByText("Empty")).toBeNull());
    expect(screen.queryByTestId("attributes-card")).toBeNull();
  });

  it("says a connection is one they cannot open, without its name", async () => {
    serveCard({ groups: [{ key: "g", label: "Data", held: 1, attributes: [view({ label: "Warehouse", type: "connection", values: [{ hidden: true }] })] }] });
    show("site", "acme-web");
    expect(await screen.findByText("A connection you do not have access to")).toBeInTheDocument();
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("never opens an address that is not a web page", async () => {
    serveCard({ groups: [{ key: "g", label: "Data", held: 1, attributes: [view({ label: "Site", type: "link", values: [{ value: "javascript:alert(1)", text: "javascript:alert(1)" }] })] }] });
    show("site", "acme-web");
    expect(await screen.findByText("javascript:alert(1)")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "javascript:alert(1)" })).toBeNull();
  });
});
