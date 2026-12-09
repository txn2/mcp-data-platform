import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { oauthClientHandlers, resetOAuthClientsMock } from "@/mocks/handlers/oauthClients";
import { OAuthClientsPage } from "./OAuthClientsPage";

const server = setupServer(...oauthClientHandlers);
beforeAll(() => server.listen());
beforeEach(() => resetOAuthClientsMock());
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <OAuthClientsPage />
    </QueryClientProvider>,
  );
  return qc;
}

describe("OAuthClientsPage (#2958)", () => {
  it("lists clients, the configuration file's read-only and a revoked one with nothing to do", async () => {
    show();
    const gemini = await screen.findByTestId("oauth-client-mcp_7f3k2a9c");
    expect(gemini).toHaveTextContent("and 1 more");
    expect(within(gemini).getAllByRole("button").map((b) => b.textContent)).toEqual(["Edit", "New secret", "Revoke"]);
    const file = screen.getByTestId("oauth-client-claude-desktop");
    expect(file).toHaveTextContent("Configuration fileRead-only");
    expect(within(file).queryByRole("button")).toBeNull();
    const old = screen.getByTestId("oauth-client-mcp_1b8d44e0");
    expect(old).toHaveTextContent("Revoked");
    expect(within(old).queryByRole("button")).toBeNull();
  });

  it("registers a client and shows its secret once", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const qc = show();
    fireEvent.click(await screen.findByRole("button", { name: "Register client" }));
    const dialog = await screen.findByRole("dialog", { name: "Register a client" });
    expect(within(dialog).getByRole("button", { name: "Register" })).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText("Name"), { target: { value: "Desk app" } });
    fireEvent.change(within(dialog).getByLabelText("Redirect URI 1"), { target: { value: "https://*.example.com" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Register" }));
    expect(await within(dialog).findByText(/cannot hold \*/)).toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText("Redirect URI 1"), { target: { value: "https://desk.example.com/cb" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add another" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Register" }));

    const shown = await screen.findByRole("dialog", { name: "Desk app is registered" });
    expect(within(shown).getByLabelText("Client secret")).toHaveValue("example-secret-shown-once");
    fireEvent.click(within(shown).getByRole("button", { name: "Copy secret" }));
    await within(shown).findByRole("button", { name: "Copied" });
    expect(writeText).toHaveBeenCalledWith("example-secret-shown-once");
    fireEvent.keyDown(shown, { key: "Escape" });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    fireEvent.click(within(shown).getByRole("button", { name: "Done" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(await screen.findByTestId("oauth-client-mcp_5d21c07be9f4a613")).toHaveTextContent("https://desk.example.com/cb");
    await waitFor(() => expect(JSON.stringify(qc.getMutationCache().getAll().map((m) => m.state))).not.toContain("shown-once"));
    vi.unstubAllGlobals();
  });

  it("edits a client", async () => {
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Edit Gemini" }));
    const dialog = await screen.findByRole("dialog", { name: "Edit Gemini" });
    fireEvent.change(within(dialog).getByLabelText("Redirect URI 2"), { target: { value: "" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(screen.getByTestId("oauth-client-mcp_7f3k2a9c")).not.toHaveTextContent("and 1 more"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("makes a new secret once it is confirmed", async () => {
    show();
    fireEvent.click(await screen.findByRole("button", { name: "New secret Gemini" }));
    const ask = await screen.findByRole("dialog", { name: "Make a new secret for Gemini?" });
    fireEvent.click(within(ask).getByRole("button", { name: "Make new secret" }));
    const shown = await screen.findByRole("dialog", { name: "Gemini has a new secret" });
    expect(within(shown).getByLabelText("Client secret")).toHaveValue("example-secret-made-again");
  });

  it("revokes a client once it is confirmed", async () => {
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Revoke Gemini" }));
    const ask = await screen.findByRole("dialog", { name: "Revoke Gemini?" });
    expect(ask).toHaveTextContent("This cannot be undone.");
    fireEvent.click(within(ask).getByRole("button", { name: "Revoke" }));
    await waitFor(() => expect(screen.getByTestId("oauth-client-mcp_7f3k2a9c")).toHaveTextContent("Revoked"));
  });

  it("offers nothing while the OAuth server is off", async () => {
    server.use(http.get("/api/v1/admin/oauth-clients", () => HttpResponse.json({ enabled: false, clients: [] })));
    show();
    expect(await screen.findByText("Sign-in through OAuth clients is off")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Register client" })).toBeNull();
  });

  it("says when the clients could not be read", async () => {
    server.use(http.get("/api/v1/admin/oauth-clients", () => new HttpResponse(null, { status: 500 })));
    show();
    expect(await screen.findByText("The OAuth clients could not be read.")).toBeInTheDocument();
  });
});
