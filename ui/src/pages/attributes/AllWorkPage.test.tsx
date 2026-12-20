import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { lastSent, serveAttributes } from "@/test/attributeHarness";
import { valueID } from "@/mocks/data/attributeStore";
import { AllWorkPage, inSentence, sectionsOf } from "./AllWorkPage";

// The page of all work with one value (#3156, #3157).

const wide = window.innerWidth;
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Object.defineProperty(window, "innerWidth", { configurable: true, value: wide });
});

const show = (route: string) => {
  const sent = serveAttributes();
  signIn("admin@example.com", false);
  const onNavigate = vi.fn();
  renderWithQuery(<AllWorkPage route={route} onNavigate={onNavigate} />);
  return { sent, onNavigate };
};

describe("AllWorkPage", () => {
  it("lists the projects with the value and their work, by kind, each with why it is here", async () => {
    const { onNavigate } = show("/attributes/client-project/billing-code/ACME-2041");
    expect(await screen.findByRole("heading", { level: 1, name: "ACME-2041" })).toBeInTheDocument();
    expect(await screen.findByText("Client project › Billing code")).toBeInTheDocument();
    const projects = await screen.findByRole("region", { name: /Projects/ });
    const parent = within(projects).getAllByRole("button", { name: "Northwind" })[0]!.closest("tr")!;
    expect(parent).toHaveTextContent("Has the value");
    expect(projects).toHaveTextContent("Sub-project of Northwind");
    const sites = screen.getByRole("region", { name: /Sites/ });
    expect(sites).toHaveTextContent("Through Northwind website");
    fireEvent.click(within(sites).getByRole("button", { name: "northwind-www" }));
    expect(onNavigate).toHaveBeenCalledWith("/sites/northwind-www");
    expect(screen.getByRole("region", { name: /Assets and collections/ })).toBeInTheDocument();
  });

  it("leaves the work of sub-projects out when asked", async () => {
    const { sent } = show("/attributes/client-project/billing-code/ACME-2041");
    await screen.findByRole("region", { name: /Sites/ });
    fireEvent.click(screen.getByLabelText("Include sub-projects"));
    await waitFor(() => expect(screen.queryByRole("region", { name: /Sites/ })).toBeNull());
    expect(lastSent(sent, "GET", "attribute-work")?.path).toContain("sub_projects=false");
  });

  it("shows one kind at a time", async () => {
    show("/attributes/client-project/billing-code/ACME-2041");
    await screen.findByRole("region", { name: /Sites/ });
    fireEvent.change(screen.getByLabelText("Kind"), { target: { value: "collection" } });
    expect(screen.queryByRole("region", { name: /Sites/ })).toBeNull();
    expect(screen.getByRole("region", { name: /Collections/ })).toBeInTheDocument();
  });

  it("opens a value named by id, and shows what it is", async () => {
    const id = valueID("client-project.email", "priya@example.com");
    const { sent } = show(`/attributes/client-project/email/${id}`);
    expect(await screen.findByRole("heading", { level: 1, name: "priya@example.com" })).toBeInTheDocument();
    expect(sent.filter((r) => r.path.includes("priya") && r.path.includes("attribute"))).toEqual([]);
  });

  it("says so when nothing they can open has the value", async () => {
    show("/attributes/client-project/billing-code/NONE-1");
    expect(await screen.findByText("No work you can open has this billing code.")).toBeInTheDocument();
  });

  it("says an attribute cannot be looked at, whether or not there is one", async () => {
    show("/attributes/client-project/secret-rate/4");
    expect(await screen.findByText("This page can't be shown")).toBeInTheDocument();
    expect(screen.queryByText(/manage_project/)).toBeNull();
  });

  it("is cards on a phone", async () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
    show("/attributes/client-project/billing-code/ACME-2041");
    const sites = await screen.findByRole("region", { name: /Sites/ });
    expect(within(sites).queryByRole("table")).toBeNull();
    expect(within(sites).getByText(/Through/)).toBeInTheDocument();
  });
});

describe("the page's words", () => {
  it("keeps an abbreviation as it is inside a sentence", () => {
    expect(inSentence("Billing code")).toBe("billing code");
    expect(inSentence("PO number")).toBe("PO number");
  });

  it("puts collections with assets, unless one kind is chosen", () => {
    const item = (kind: "asset" | "collection") => ({ kind, id: kind, name: kind, facts: {}, reasons: [] });
    const work = { filters: [], kinds: ["asset" as const, "collection" as const], items: { asset: [item("asset")], collection: [item("collection")] } };
    expect(sectionsOf(work, "").map((s) => [s.title, s.items.length])).toEqual([["Assets and collections", 2]]);
    expect(sectionsOf(work, "collection").map((s) => s.title)).toEqual(["Collections"]);
  });
});
