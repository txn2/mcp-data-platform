import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { Resource } from "@/api/resources/types";
import { ServedAt } from "./ServedAt";

// A file's details give the address it answers at on each site that serves its
// folder, and its original name (#3568).
const LOBBY = { id: "res-7", filename: "lobby-front.png", original_filename: "Lobby-front.PNG" } as Resource;
const DEV = "https://harbor--dev.pages.example.com/media/team-photos/lobby-front.png";
const PROD = "https://harbor.pages.example.com/media/team-photos/lobby-front.png";

function show(resource: Resource, body: unknown, status = 200) {
  const asked = vi.fn((_: RequestInfo | URL) => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })));
  vi.stubGlobal("fetch", asked);
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ServedAt resource={resource} />
    </QueryClientProvider>,
  );
  return asked;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Addresses on sites", () => {
  it("lists each site and environment with a link, and the original name", async () => {
    const asked = show(LOBBY, { addresses: [{ site: "harbor", environment: "dev", address: DEV }, { site: "harbor", environment: "prod", address: PROD }], others: true });
    expect((await screen.findByRole("link", { name: PROD })).getAttribute("href")).toBe(PROD);
    expect(screen.getByRole("link", { name: DEV })).toBeTruthy();
    expect(screen.getByText("harbor, prod")).toBeTruthy();
    expect(screen.getByTestId("served-at").textContent).toContain("as Lobby-front.PNG get it too");
    expect(screen.getByText("It also answers at site addresses you cannot open.")).toBeTruthy();
    expect(String(asked.mock.calls[0]![0])).toContain("/api/v1/resources/res-7/site-addresses");
  });

  it("does not repeat a name that is the address", async () => {
    show({ ...LOBBY, original_filename: "lobby-front.png" }, { addresses: [{ site: "harbor", environment: "prod", address: PROD }], others: false });
    await screen.findByRole("link", { name: PROD });
    expect(screen.getByTestId("served-at").textContent).not.toContain("get it too");
  });

  it("names no site the reader cannot open", async () => {
    show(LOBBY, { addresses: [], others: true });
    expect(await screen.findByText("It answers at site addresses you cannot open.")).toBeTruthy();
  });

  it("shows nothing for a file no site serves, and says when it could not be read", async () => {
    const asked = show(LOBBY, { addresses: [], others: false });
    await vi.waitFor(() => expect(asked).toHaveBeenCalled());
    expect(screen.queryByTestId("served-at")).toBeNull();
    cleanup();
    show(LOBBY, { detail: "down" }, 500);
    expect(await screen.findByText("The addresses of this file on sites could not be read.")).toBeTruthy();
  });
});
