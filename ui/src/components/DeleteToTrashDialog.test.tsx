import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { DeleteToTrashDialog } from "./DeleteToTrashDialog";

// #3549: deleting an asset or a collection says it goes to Trash, for how long
// it can be restored on this deployment, and what stops until it is.

function open(kind: "asset" | "collection", retention: number | "fails", error?: Error) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      retention === "fails"
        ? new Response("{}", { status: 500 })
        : new Response(JSON.stringify({ items: [], total: 0, retention_days: retention }), {
            headers: { "Content-Type": "application/json" },
          }),
    ),
  );
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DeleteToTrashDialog kind={kind} name="Store <b>reports</b>" open onOpenChange={vi.fn()} deleting={false} error={error} onConfirm={vi.fn()} />
    </QueryClientProvider>,
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("DeleteToTrashDialog (#3549)", () => {
  it("says an asset can be restored for this deployment's number of days", async () => {
    open("asset", 45);
    await waitFor(() =>
      expect(screen.getByRole("dialog")).toHaveTextContent(
        "It goes to Trash and can be restored from there for 45 days. Links and shares to it stop working until it is restored.",
      ),
    );
    expect(screen.getByRole("dialog")).not.toHaveTextContent("cannot be undone");
    expect(screen.getByRole("heading", { name: "Delete Store <b>reports</b>?" })).toBeInTheDocument();
  });

  it("says a collection's assets stay", async () => {
    open("collection", 1);
    await waitFor(() =>
      expect(screen.getByRole("dialog")).toHaveTextContent(
        "The collection goes to Trash and can be restored from there for 1 day. The assets in it stay in Assets.",
      ),
    );
  });

  it("names no number it could not read", async () => {
    open("asset", "fails");
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(screen.getByRole("dialog")).toHaveTextContent("It goes to Trash and can be restored from there. Links");
  });

  it("shows why a delete failed", () => {
    open("asset", 30, new Error("only the owner can delete this asset"));
    expect(screen.getByRole("alert")).toHaveTextContent("The asset was not deleted. only the owner can delete this asset");
  });
});
