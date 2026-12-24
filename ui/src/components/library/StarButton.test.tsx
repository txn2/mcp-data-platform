import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StarButton } from "./StarButton";
import { FavoritesPanel } from "@/components/layout/nav/panels";
import { recordOpen } from "@/api/portal/hooks/library";

// The star and the favorites panel read and write the favorites routes (#2504);
// fetch is stubbed so the requests they make are what is checked.

const calls: { method: string; url: string; body?: string }[] = [];
let favorites: unknown[] = [];

beforeEach(() => {
  calls.length = 0;
  favorites = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ method: init?.method ?? "GET", url, body: init?.body as string | undefined });
      if ((init?.method ?? "GET") === "GET") {
        return new Response(JSON.stringify({ items: favorites }), { status: 200 });
      }
      return new Response(null, { status: 204 });
    }),
  );
});

afterEach(() => vi.unstubAllGlobals());

function renderWith(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}

describe("StarButton", () => {
  it("stars an item that is not a favorite", async () => {
    renderWith(<StarButton kind="asset" id="a1" />);
    const btn = await screen.findByRole("button", { name: "Star. Add to favorites" });
    fireEvent.click(btn);
    await waitFor(() => expect(calls.some((c) => c.method === "PUT" && c.url.endsWith("/favorites/asset/a1"))).toBe(true));
  });

  it("removes a favorite, as the round button over a card", async () => {
    favorites = [{ kind: "collection", id: "c1", name: "Finance", at: "2026-11-19T00:00:00Z" }];
    renderWith(<StarButton kind="collection" id="c1" variant="icon" />);
    const btn = await screen.findByRole("button", { name: "Remove from favorites" });
    expect(btn.getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(btn);
    await waitFor(() =>
      expect(calls.some((c) => c.method === "DELETE" && c.url.endsWith("/favorites/collection/c1"))).toBe(true),
    );
  });
});

describe("the favorites panel", () => {
  it("lists every favorite by what it is and opens one", async () => {
    favorites = [
      { kind: "asset", id: "a1", name: "Churn dashboard", at: "2026-11-19T00:00:00Z" },
      { kind: "collection", id: "c1", name: "Finance reports", at: "2026-11-19T00:00:00Z" },
    ];
    const onGo = vi.fn();
    renderWith(<FavoritesPanel at="/" onGo={onGo} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Finance reports/ }));
    expect(onGo).toHaveBeenCalledWith("/collections/c1");
    fireEvent.click(screen.getByRole("button", { name: /^Churn dashboard/ }));
    expect(onGo).toHaveBeenCalledWith("/assets/a1");
  });

  it("finds one among many, and says when nothing has the words", async () => {
    favorites = Array.from({ length: 9 }, (_, i) => ({ kind: "asset", id: `a${i}`, name: `Report ${i}`, at: "2026-11-19T00:00:00Z" }));
    renderWith(<FavoritesPanel at="/" onGo={vi.fn()} />);
    fireEvent.change(await screen.findByRole("searchbox", { name: "Find a favorite" }), { target: { value: "report 7" } });
    expect(screen.getAllByRole("listitem")).toHaveLength(1);
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "zebra" } });
    expect(screen.getByRole("status")).toHaveTextContent("Nothing has “zebra” in it.");
    fireEvent.click(screen.getByRole("button", { name: "Show all" }));
    expect(screen.getAllByRole("listitem")).toHaveLength(9);
  });

  it("says how to get one when there are none", async () => {
    renderWith(<FavoritesPanel at="/" onGo={vi.fn()} />);
    expect(await screen.findByText("No favorites yet")).toBeInTheDocument();
  });

  it("says that they could not be loaded, and tries again", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("{}", { status: 500 })));
    renderWith(<FavoritesPanel at="/" onGo={vi.fn()} />);
    expect(await screen.findByText("Your favorites could not be loaded")).toBeInTheDocument();
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ items: [] }), { status: 200 })));
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("No favorites yet")).toBeInTheDocument();
  });
});

describe("recordOpen", () => {
  it("posts the open and swallows a failure", async () => {
    await recordOpen("asset", "a1");
    expect(calls[0]).toMatchObject({ method: "POST" });
    expect(JSON.parse(calls[0]!.body!)).toEqual({ kind: "asset", id: "a1" });

    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ detail: "no" }), { status: 404 })));
    await expect(recordOpen("asset", "missing")).resolves.toBeUndefined();
  });
});

describe("StarButton: a star the listing reports (#3073)", () => {
  it("takes the listing's state over the favorites list, and shows a click at once", async () => {
    favorites = [];
    renderWith(<StarButton kind="asset" id="a9" variant="icon" starred />);
    const btn = screen.getByRole("button", { name: "Remove from favorites" });
    fireEvent.click(btn);
    expect(screen.getByRole("button", { name: "Add to favorites" })).toBeInTheDocument();
    await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.url.endsWith("/favorites/asset/a9"))).toBe(true));
  });
});
