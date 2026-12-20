import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { UnifiedSearch } from "./UnifiedSearch";
import { hitDestination } from "./hitDestination";

// Search by attributes (#3156, #3157): with words or without, against the
// whole mock portal.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

function show(search: string) {
  window.history.replaceState(null, "", `/portal/knowledge${search}`);
  const asked: URLSearchParams[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      if (url.pathname.endsWith("/portal/search")) asked.push(url.searchParams);
      return (await getResponse(handlers, new Request(url, init))) ?? new Response("{}", { status: 404 });
    }),
  );
  signIn("admin@example.com", false);
  const onOpen = vi.fn();
  renderWithQuery(<UnifiedSearch onOpen={onOpen} />);
  return { asked, onOpen };
}

const card = (name: string) => screen.findByRole("button", { name }).then((b) => b.closest("div.rounded-xl") as HTMLElement);

describe("UnifiedSearch by attributes", () => {
  it("finds work with a filter and no words, and says why each item matches", async () => {
    const { asked, onOpen } = show("?attr=client-project.billing-code:is:ACME-2041");
    const site = await card("northwind-www");
    expect(site).toHaveTextContent("Site");
    expect(site).toHaveTextContent("Billing code ACME-2041");
    expect(site).toHaveTextContent("through Northwind website");
    expect(asked[0]!.getAll("attr")).toEqual(["client-project.billing-code:is:ACME-2041"]);
    expect(asked[0]!.get("q") ?? "").toBe("");
    fireEvent.click(within(site).getByRole("button", { name: "northwind-www" }));
    expect(hitDestination(onOpen.mock.calls[0]![0])).toEqual({ href: "/sites/northwind-www" });
    expect(screen.getByText("Billing code is ACME-2041")).toBeInTheDocument();
  });

  it("says a value is on the item itself when it is", async () => {
    show("?attr=client-deliverable.billing-code:is:ACME-2041");
    expect(await card("Q4 Revenue Dashboard")).toHaveTextContent("on the asset itself");
  });

  it("sends the filter with the words, and keeps it when the words change", async () => {
    const { asked } = show("?attr=client-deliverable.billing-code:is:ACME-2041");
    await card("Q4 Revenue Dashboard");
    fireEvent.change(screen.getByRole("textbox", { name: "Search all knowledge" }), { target: { value: "revenue" } });
    await waitFor(() => expect(asked[asked.length - 1]!.get("q")).toBe("revenue"));
    expect(asked[asked.length - 1]!.getAll("attr")).toHaveLength(1);
  });

  it("says nothing they can open matches", async () => {
    show("?attr=client-project.billing-code:is:NONE-1");
    expect(await screen.findByText("Nothing you can open matches.")).toBeInTheDocument();
  });

  it("shows why a filter is refused", async () => {
    show("?attr=gone.gone:set");
    expect(await screen.findByText("This filter can't be used")).toBeInTheDocument();
    expect(screen.getByText('"gone.gone" is not an attribute you can filter by')).toBeInTheDocument();
  });

  it("asks nothing until there are words or a filter", async () => {
    const { asked } = show("");
    expect(await screen.findByRole("button", { name: "Attributes" })).toBeInTheDocument();
    expect(asked).toEqual([]);
  });
});
