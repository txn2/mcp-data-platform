import { describe, it, expect, vi, afterEach } from "vitest";
import { screen, fireEvent, waitFor } from "@testing-library/react";
import { mockApplicationBundle } from "@/mocks/data/applications";
import { renderWithQuery, serveApplications, signIn } from "@/test/applicationHarness";
import { ApplicationsPage } from "./ApplicationsPage";

afterEach(() => {
  vi.unstubAllGlobals();
});

/** choose picks an option of a Radix select, opened from the keyboard: jsdom has no PointerEvent. */
async function choose(control: RegExp, option: RegExp) {
  fireEvent.keyDown(screen.getByLabelText(control), { key: "Enter" });
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

function renderPage() {
  const onNavigate = vi.fn();
  renderWithQuery(<ApplicationsPage onNavigate={onNavigate} />);
  return onNavigate;
}

describe("ApplicationsPage", () => {
  it("lists every application with its owner and current release", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();

    const shop = await screen.findByTestId("application-row-app-shop");
    expect(shop).toHaveTextContent("shop");
    expect(shop).toHaveTextContent("sarah.chen@example.com");
    expect(shop).toHaveTextContent("3");
    expect(screen.getByTestId("application-row-app-intake")).toHaveTextContent("None");
  });

  it("covers every page of the list, in the table and in Needs attention (#3043)", async () => {
    const counts = { known: true, problems: 0, blocking: 0, unreleased: 0, migrations: [] };
    const all = Array.from({ length: 130 }, (_, i) => ({
      id: `app-${i}`, name: `app-${i}`, description: "", owner_email: "sarah.chen@example.com", connection: "", schema: "",
      schema_adopted_version: 0, current_release: 1, created_by: "sarah.chen@example.com", created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-01T00:00:00Z", part_count: 0, environments: [], counts: { ...counts, problems: i === 129 ? 1 : 0 },
    }));
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string) => {
        const url = new URL(input, window.location.origin);
        if (!url.pathname.endsWith("/portal/applications")) return new Response("{}", { status: 404 });
        const offset = Number(url.searchParams.get("offset"));
        const page = all.slice(offset, offset + Number(url.searchParams.get("limit")));
        return new Response(JSON.stringify({ applications: page, total: all.length }), { status: 200 });
      }),
    );
    signIn("j.martinez@example.com", false);
    renderPage();
    expect(await screen.findByTestId("application-row-app-129")).toBeInTheDocument();
    expect(screen.getAllByTestId(/^application-row-/)).toHaveLength(130);
    fireEvent.click(screen.getByRole("button", { name: /^Needs attention 1/ }));
    expect(screen.getAllByTestId(/^application-row-/)).toHaveLength(1);
    window.history.replaceState(null, "", window.location.pathname);
  });

  it("opens an application from its row", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    const onNavigate = renderPage();

    fireEvent.click(await screen.findByTestId("application-row-app-shop"));
    expect(onNavigate).toHaveBeenCalledWith("/applications/app-shop");
  });

  it("offers Import to administrators only", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    const { unmount } = renderWithQuery(<ApplicationsPage onNavigate={vi.fn()} />);
    await screen.findByTestId("application-row-app-shop");
    expect(screen.getByRole("button", { name: "New application" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Import" })).toBeNull();
    unmount();

    signIn("admin@example.com", true);
    renderPage();
    await screen.findByTestId("application-row-app-shop");
    expect(screen.getByRole("button", { name: "Import" })).toBeInTheDocument();
  });

  it("creates an application from the dialog and opens it", async () => {
    const sent = serveApplications();
    signIn("j.martinez@example.com", false);
    const onNavigate = renderPage();
    await screen.findByTestId("application-row-app-shop");

    fireEvent.click(screen.getByRole("button", { name: "New application" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "ledger" } });
    fireEvent.change(screen.getByLabelText("Description"), { target: { value: "The books" } });
    await choose(/^Database$/, /^acme-shop/);
    fireEvent.change(screen.getByLabelText("New schema name"), { target: { value: "ledger" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => expect(onNavigate).toHaveBeenCalledWith("/applications/app-ledger"));
    const post = sent.find((r) => r.method === "POST" && r.path === "/api/v1/portal/applications");
    expect(post?.body).toEqual({
      name: "ledger",
      description: "The books",
      environments: ["dev", "prod"],
      connection: "acme-shop",
      schema: "ledger",
    });
  });

  // #2491: what each field accepts is said before Create, not after.
  it("guides the new application: name rule, no database, held schemas", async () => {
    const sent = serveApplications();
    signIn("j.martinez@example.com", false);
    const onNavigate = renderPage();
    await screen.findByTestId("application-row-app-shop");
    fireEvent.click(screen.getByRole("button", { name: "New application" }));

    expect(screen.getByText(/lowercase letters, digits and hyphens, starting with a letter; at most 63/i)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Order System" } });
    expect(screen.getByText(/Not a valid name/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create" })).toBeDisabled();

    // No database is a choice, and the schema is asked for only with one.
    expect(screen.getByLabelText("Database")).toHaveTextContent("None (no database)");
    expect(screen.queryByLabelText("Schema")).toBeNull();

    // A schema another application holds is listed and cannot be chosen.
    await choose(/^Database$/, /^acme-shop/);
    fireEvent.keyDown(screen.getByLabelText("Schema"), { key: "Enter" });
    const held = screen.getByRole("option", { name: "shop (held by shop)" });
    expect(held).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByRole("option", { name: "public" })).not.toHaveAttribute("aria-disabled");
    fireEvent.keyDown(held, { key: "Escape" });

    fireEvent.click(screen.getByRole("button", { name: "About applications" }));
    expect(onNavigate).toHaveBeenCalledWith("/knowledge/pages/platform-applications");

    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "order-system" } });
    await choose(/^Database$/, /^None \(no database\)/);
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() =>
      expect(sent.some((r) => r.method === "POST" && r.path === "/api/v1/portal/applications")).toBe(true),
    );
    const post = sent.find((r) => r.method === "POST" && r.path === "/api/v1/portal/applications");
    expect(post?.body).toEqual({ name: "order-system", description: "", environments: ["dev", "prod"] });
  });

  it("shows the server's refusal when the name is taken", async () => {
    serveApplications();
    signIn("j.martinez@example.com", false);
    renderPage();
    await screen.findByTestId("application-row-app-shop");

    fireEvent.click(screen.getByRole("button", { name: "New application" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "shop" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    expect(await screen.findByText(/already exists/)).toBeInTheDocument();
  });

  it("imports a bundle with one name field per name it refers to", async () => {
    const sent = serveApplications();
    signIn("admin@example.com", true);
    const onNavigate = renderPage();
    await screen.findByTestId("application-row-app-shop");

    fireEvent.click(screen.getByRole("button", { name: "Import" }));
    const file = new File([JSON.stringify(mockApplicationBundle)], "shop.json", {
      type: "application/json",
    });
    fireEvent.change(screen.getByLabelText("Bundle"), { target: { files: [file] } });

    // Every name, prefilled with itself.
    const connection = (await screen.findByLabelText("acme-shop")) as HTMLInputElement;
    expect(connection.value).toBe("acme-shop");
    expect((screen.getByLabelText("stripe-key") as HTMLInputElement).value).toBe("stripe-key");
    expect((screen.getByLabelText("billing-events") as HTMLInputElement).value).toBe(
      "billing-events",
    );

    fireEvent.change(connection, { target: { value: "orders" } });
    const buttons = screen.getAllByRole("button", { name: "Import" });
    fireEvent.click(buttons[buttons.length - 1]!);

    await waitFor(() => expect(onNavigate).toHaveBeenCalledWith("/applications/shop"));
    const post = sent.find((r) => r.path === "/api/v1/portal/applications/import");
    expect(post?.body).toEqual({
      bundle: mockApplicationBundle,
      map: { "acme-shop": "orders", "billing-events": "billing-events", "stripe-key": "stripe-key" },
    });
  });

  it("refuses a file that is not a bundle", async () => {
    serveApplications();
    signIn("admin@example.com", true);
    renderPage();
    await screen.findByTestId("application-row-app-shop");

    fireEvent.click(screen.getByRole("button", { name: "Import" }));
    const file = new File(["not json"], "x.json", { type: "application/json" });
    fireEvent.change(screen.getByLabelText("Bundle"), { target: { files: [file] } });

    expect(await screen.findByText("This file is not an application bundle.")).toBeInTheDocument();
  });
});
