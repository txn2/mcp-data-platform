import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, waitFor } from "@testing-library/react";
import { renderWithQuery, serveApplications, signIn } from "@/test/applicationHarness";
import { ApplicationsPage, matches } from "./ApplicationsPage";
import type { ApplicationSummary } from "@/api/portal/hooks/applications";

// The Applications list's search (#2874): it narrows as it is typed, ignoring
// case, on name, description and owner, keeps the search in the address, says
// when nothing matches, and lays each application out as one row on a narrow
// screen.

const width = window.innerWidth;

beforeEach(() => {
  window.history.replaceState(null, "", "/portal/applications");
});

afterEach(() => {
  vi.unstubAllGlobals();
  Object.defineProperty(window, "innerWidth", { configurable: true, value: width });
});

function renderPage() {
  return renderWithQuery(<ApplicationsPage onNavigate={vi.fn()} />);
}

function search() {
  return screen.getByRole("searchbox", { name: "Search applications" });
}

describe("ApplicationsPage search", () => {
  it("narrows by name, description or owner whatever the letter case", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();
    await screen.findByTestId("application-row-app-shop");

    fireEvent.change(search(), { target: { value: "SHOP" } });
    expect(screen.getByTestId("application-row-app-shop")).toBeInTheDocument();
    expect(screen.queryByTestId("application-row-app-intake")).toBeNull();
    expect(screen.getByTestId("applications-matched")).toHaveTextContent("1 application matches SHOP");

    fireEvent.change(search(), { target: { value: "submissions are filed" } });
    expect(screen.getByTestId("application-row-app-intake")).toBeInTheDocument();
    expect(screen.queryByTestId("application-row-app-shop")).toBeNull();

    fireEvent.change(search(), { target: { value: "Sarah.Chen@" } });
    expect(screen.getByTestId("application-row-app-shop")).toBeInTheDocument();
    expect(screen.queryByTestId("application-row-app-intake")).toBeNull();
  });

  it("keeps the search in the address and clears it from there", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();
    await screen.findByTestId("application-row-app-shop");

    fireEvent.change(search(), { target: { value: "intake" } });
    expect(new URLSearchParams(window.location.search).get("q")).toBe("intake");
    fireEvent.change(search(), { target: { value: "" } });
    expect(new URLSearchParams(window.location.search).has("q")).toBe(false);
    expect(screen.getByTestId("application-row-app-shop")).toBeInTheDocument();
    expect(screen.getByTestId("application-row-app-intake")).toBeInTheDocument();
  });

  it("opens filtered when the address carries q", async () => {
    window.history.replaceState(null, "", "/portal/applications?q=intake");
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();
    await screen.findByTestId("application-row-app-intake");
    expect(search()).toHaveValue("intake");
    expect(screen.queryByTestId("application-row-app-shop")).toBeNull();
  });

  it("says when nothing matches and offers to clear the search", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();
    await screen.findByTestId("application-row-app-shop");

    fireEvent.change(search(), { target: { value: "payrol" } });
    const none = screen.getByTestId("applications-none-matched");
    expect(none).toHaveTextContent("No application matches payrol");
    fireEvent.click(screen.getByRole("button", { name: "Clear the search" }));
    expect(screen.getByTestId("application-row-app-shop")).toBeInTheDocument();
    expect(search()).toHaveValue("");
    expect(new URLSearchParams(window.location.search).has("q")).toBe(false);
  });

  it("still says No applications, with no search, on a deployment with none", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ applications: [], total: 0 }), { status: 200 })));
    signIn("j.martinez@example.com", false);
    renderPage();
    expect(await screen.findByText("No applications")).toBeInTheDocument();
    expect(screen.queryByRole("searchbox", { name: "Search applications" })).toBeNull();
  });

  it("lays each application out as one row on a narrow screen, search included", async () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();
    const rows = await screen.findByTestId("application-rows");
    const shop = screen.getByTestId("application-row-app-shop");
    expect(rows).toContainElement(shop);
    expect(shop).toHaveTextContent("sarah.chen@example.com");
    expect(shop).toHaveTextContent("Release 3");
    expect(screen.getByTestId("application-row-app-intake")).toHaveTextContent("Not released");

    fireEvent.change(search(), { target: { value: "intake" } });
    await waitFor(() => expect(screen.queryByTestId("application-row-app-shop")).toBeNull());
  });
});

describe("matches", () => {
  const a = { name: "billing-portal", description: "Invoices", owner_email: "Dana@Example.com" } as ApplicationSummary;
  it.each([
    ["", true],
    ["BILLING", true],
    ["invoice", true],
    ["dana@example", true],
    ["payroll", false],
  ])("%s → %s", (q, want) => {
    expect(matches(a, q)).toBe(want);
  });
});
