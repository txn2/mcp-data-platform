import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { ApiError } from "@/api/portal/client";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { lastSent, serveAttributes } from "@/test/attributeHarness";
import { AttributeChips, FilterRefused } from "./AttributeChips";
import { AttributeFilter } from "./AttributeFilter";
import { useAttributeParam } from "./attributeTerms";

// The Attributes filter every list carries (#3156, #3157): what is offered,
// what reaches the address, and what never does.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

const address = () => new URLSearchParams(window.location.search).getAll("attr");

function Bar() {
  const [terms, setTerms] = useAttributeParam();
  return (
    <>
      <AttributeFilter kind="project" terms={terms} onChange={setTerms} />
      <AttributeChips kind="project" terms={terms} onChange={setTerms} />
    </>
  );
}

async function choose(label: string) {
  fireEvent.keyDown(await screen.findByRole("button", { name: /^Attributes/ }), { key: "Enter" });
  fireEvent.click(await screen.findByRole("button", { name: new RegExp(`^${label}`) }));
}

const apply = () => fireEvent.click(screen.getByRole("button", { name: "Apply" }));
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

function setUp() {
  const sent = serveAttributes();
  signIn("admin@example.com", false);
  renderWithQuery(<Bar />);
  return sent;
}

describe("AttributeFilter", () => {
  it("finds an attribute, filters by its value, and shows a chip that takes it off", async () => {
    setUp();
    await choose("Billing code");
    type("Value", "ACME-2041");
    apply();
    expect(address()).toEqual(["client-project.billing-code:is:ACME-2041"]);
    expect(await screen.findByText("Billing code is ACME-2041")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Attributes: 1" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Remove Billing code is ACME-2041" }));
    expect(address()).toEqual([]);
    expect(screen.queryByText("Billing code is ACME-2041")).toBeNull();
  });

  it("narrows the attributes offered as a name is typed", async () => {
    setUp();
    fireEvent.keyDown(await screen.findByRole("button", { name: "Attributes" }), { key: "Enter" });
    type("Find an attribute", "phase");
    expect(screen.getByRole("button", { name: "Phase" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Billing code" })).toBeNull();
    type("Find an attribute", "nothing like it");
    expect(screen.getByText("No attribute has that name.")).toBeInTheDocument();
  });

  it("takes several options, and a range of days", async () => {
    setUp();
    await choose("Service level");
    fireEvent.click(screen.getByLabelText("Standard"));
    fireEvent.click(screen.getByLabelText("Retainer"));
    apply();
    expect(await screen.findByText("Service level is Standard or Retainer")).toBeInTheDocument();
    await choose("Initial engagement date");
    type("From", "2026-11-01");
    type("To", "2026-11-30");
    apply();
    expect(address()).toEqual(["client-project.service-level:is:standard|retainer", "client-project.engaged:between:2026-11-01..2026-11-30"]);
  });

  it("asks nothing more when an attribute only has to be set", async () => {
    setUp();
    await choose("Billing code");
    type("Match", "not_set");
    expect(screen.queryByLabelText("Value")).toBeNull();
    apply();
    expect(address()).toEqual(["client-project.billing-code:not_set"]);
  });

  it("opens on the filter that is there, and changes it", async () => {
    window.history.replaceState(null, "", "/projects?q=a&attr=client-project.engaged:after:2026-11-01");
    setUp();
    await screen.findByText("Initial engagement date is after Nov 1, 2026");
    await choose("Initial engagement date");
    expect(screen.getByLabelText("Match")).toHaveValue("after");
    expect(screen.getByLabelText("Value")).toHaveValue("2026-11-01");
    type("Match", "before");
    apply();
    expect(address()).toEqual(["client-project.engaged:before:2026-11-01"]);
    expect(new URLSearchParams(window.location.search).get("q")).toBe("a");
  });

  it.each([
    ["Email", "priya@example.com", { attribute: "client-project.email", value: "priya@example.com" }],
    ["Phone numbers", "+1 310 555 0142", { attribute: "client-project.phone", value: "+1 310 555 0142" }],
  ])("looks %s up and puts its id in the address, never what was typed", async (label, typed, body) => {
    const sent = setUp();
    await choose(label);
    type("Value", typed);
    apply();
    await screen.findByText(`${label} is ${typed}`);
    expect(address()).toEqual([expect.stringMatching(/:id:atv_\d+$/)]);
    expect(lastSent(sent, "POST", "attribute-value-id")?.body).toEqual(body);
    const typedAnywhere = new RegExp(typed.slice(1, 8).replace("+", "\\+"));
    expect(decodeURIComponent(window.location.href)).not.toMatch(typedAnywhere);
    expect(sent.filter((r) => typedAnywhere.test(decodeURIComponent(r.path)))).toEqual([]);
  });

  it("looks a managers-only amount up with its currency", async () => {
    const sent = setUp();
    await choose("Rate");
    expect(screen.queryByRole("option", { name: "contains" })).toBeNull();
    type("Value", "185");
    apply();
    await waitFor(() => expect(lastSent(sent, "POST", "attribute-value-id")?.body).toEqual({ attribute: "client-project.rate", value: { amount: "185", currency: "USD" } }));
  });

  it("says nothing has a value that is not there, and leaves the list as it is", async () => {
    setUp();
    await choose("Email");
    type("Value", "nobody@example.com");
    apply();
    expect(await screen.findByRole("alert")).toHaveTextContent("Nothing you can open has this value.");
    expect(address()).toEqual([]);
  });

  it("is not there when no attribute is defined for the kind", async () => {
    const sent = serveAttributes(http.get("/api/v1/portal/attribute-groups", () => HttpResponse.json({ groups: [] })));
    renderWithQuery(<Bar />);
    await waitFor(() => expect(lastSent(sent, "GET", "attribute-groups")).toBeDefined());
    expect(screen.queryByRole("button", { name: /Attributes/ })).toBeNull();
  });

  it("offers a site its own attributes and its project's, and no other kind's", async () => {
    serveAttributes();
    renderWithQuery(<AttributeFilter kind="site" terms={[]} onChange={vi.fn()} />);
    fireEvent.keyDown(await screen.findByRole("button", { name: "Attributes" }), { key: "Enter" });
    expect(await screen.findByRole("region", { name: "Client deliverable" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Client project" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Review" })).toBeNull();
  });

  it("stops at ten filters, and still changes one of them", async () => {
    serveAttributes();
    function Full() {
      const [terms, setTerms] = useState(["client-project.billing-code:set", ...Array.from({ length: 9 }, (_, i) => `other.a${i}:set`)]);
      return <AttributeFilter kind="project" terms={terms} onChange={setTerms} />;
    }
    renderWithQuery(<Full />);
    fireEvent.keyDown(await screen.findByRole("button", { name: "Attributes: 10" }), { key: "Enter" });
    expect(await screen.findByText("A list takes 10 filters at once. Remove one to add another.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Phase" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Billing code" })).toBeEnabled();
  });
});

describe("a filter the server refuses", () => {
  it("shows its message and what to do", () => {
    renderWithQuery(<FilterRefused error={new ApiError(400, '"x" is not an attribute you can filter by; manage_project command=attributes lists them')} nouns="sites" />);
    expect(screen.getByText("This filter can't be used")).toBeInTheDocument();
    expect(screen.getByText('"x" is not an attribute you can filter by')).toBeInTheDocument();
    expect(screen.getByText("Remove it to see your sites.")).toBeInTheDocument();
  });

  it("shows any other failure as it is", () => {
    renderWithQuery(<FilterRefused error={new ApiError(500, "the store is away")} nouns="sites" />);
    expect(screen.queryByText("This filter can't be used")).toBeNull();
    expect(screen.getByText("the store is away")).toBeInTheDocument();
  });
});
