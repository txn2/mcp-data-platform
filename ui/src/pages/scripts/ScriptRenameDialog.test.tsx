import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { getResponse } from "msw";
import { scriptHandlers } from "@/mocks/handlers/scripts";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import { ScriptRenameDialog } from "./ScriptRenameDialog";

// Renaming an automation (#2875): the platform's account of what stays and
// what changes before anything changes, a name another automation holds
// refused, and a library a runnable version loads refused with those versions
// listed. Answered by the same MSW handlers the dev mocks use.

interface Sent {
  method: string;
  path: string;
  body: unknown;
}

function serve(): Sent[] {
  const sent: Sent[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      sent.push({ method: init?.method ?? "GET", path: url.pathname + url.search, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      const res = await getResponse(scriptHandlers, new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

function open(contract: Partial<ScriptContract> & { id: string; name: string }) {
  const onClose = vi.fn();
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <ScriptRenameDialog scriptId={contract.id} contract={contract as ScriptContract} onClose={onClose} />
    </QueryClientProvider>,
  );
  return onClose;
}

afterEach(() => vi.unstubAllGlobals());

describe("ScriptRenameDialog", () => {
  it("says what stays and changes, then renames", async () => {
    const sent = serve();
    const onClose = open({ id: "script-002", name: "dormant-accounts", display_name: "Dormant accounts" });
    expect(screen.getByText("The display name, Dormant accounts, stays as it is.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "idle-accounts" } });

    const effects = await screen.findByTestId("script-rename-effects");
    expect(effects).toHaveTextContent("Its 2 output files. The next run adds versions to them");
    expect(effects).toHaveTextContent("Its runs are recorded as script:idle-accounts from now on.");
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    const put = sent.find((r) => r.method === "PUT");
    expect(put).toEqual({ method: "PUT", path: "/api/v1/portal/scripts/script-002/name", body: { name: "idle-accounts" } });
  });

  it("refuses a name another automation holds", async () => {
    serve();
    open({ id: "script-002", name: "dormant-accounts" });
    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "daily-sales-report" } });
    expect(await screen.findByText(/Another automation is named daily-sales-report/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Rename" })).toBeDisabled();
  });

  it("checks the naming rule as it is typed", () => {
    serve();
    open({ id: "script-002", name: "dormant-accounts" });
    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "Bad Name" } });
    expect(screen.getByText(/lowercase letters, digits, hyphens and underscores/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Rename" })).toBeDisabled();
  });

  it("refuses a library a runnable version loads, naming the versions", async () => {
    serve();
    open({ id: "script-006", name: "date-windows", library: true });
    expect(screen.getByText("A library.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "report-windows" } });

    const refusal = await screen.findByTestId("script-rename-loaders");
    expect(refusal).toHaveTextContent("date-windows isn't renamed.");
    expect(refusal).toHaveTextContent("daily-sales-report");
    expect(refusal).toHaveTextContent("the latest saved version");
    expect(screen.queryByRole("button", { name: "Rename" })).toBeNull();
    expect(screen.getAllByRole("button", { name: "Close" }).length).toBeGreaterThan(1);
  });
});
