import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { useRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { FindBox } from "@/components/layout/find/FindBox";
import type { PortalAccess } from "@/lib/portalAccess";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { SearchPage } from "./SearchPage";

// The places of the portal in the search field and among all results (#3640).

const SEARCH = "*/api/v1/portal/search";
const hit = (source: string, ref: string, text: string, score: number) => ({ source, ref, text, score });
const items = http.get(SEARCH, () => HttpResponse.json({
  groups: [{ source: "assets", hits: [hit("assets", "a1", "Storage plan for the Leeds warehouse", 0.9)] }, { source: "scripts", hits: [hit("scripts", "s1", "Clean up old storage exports", 0.8)] }],
  coverage: [{ source: "assets", matched: 1 }, { source: "scripts", matched: 1 }],
}));
const down = http.get(SEARCH, () => HttpResponse.json({ detail: "the index is down" }, { status: 503 }));

afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.unstubAllGlobals();
});

function Field({ onGo }: { onGo: (path: string) => void }) {
  return <FindBox field={useRef<HTMLInputElement>(null)} onGo={onGo} />;
}

function start(answer: HttpHandler, { admin = true, portal }: { admin?: boolean; portal?: PortalAccess } = {}) {
  signIn("sam@example.com", admin);
  if (portal) useAuthStore.setState((s) => ({ user: { ...s.user!, portal } }));
  return serve(answer);
}
function type(words: string) {
  const onGo = vi.fn();
  renderAt("/", () => <Field onGo={onGo} />);
  const field = screen.getByRole("combobox", { name: "Search everything" });
  fireEvent.focus(field);
  fireEvent.change(field, { target: { value: words } });
  return { onGo, field };
}
const show = (address: string) => {
  const onNavigate = vi.fn();
  renderAt(address, ({ currentPath }) => <SearchPage location={currentPath} onNavigate={onNavigate} />);
  return onNavigate;
};
const named = (group: HTMLElement) => within(group).getAllByRole("option").map((o) => o.textContent);

describe("the search field", () => {
  it("shows places before the service answers, up to five, and opens the first with Enter", async () => {
    start(items);
    const { onGo, field } = type("storage");
    const group = screen.getByRole("group", { name: "Portal" });
    expect(named(group)).toEqual(["StorageIn Admin", "StorageIn Settings", "Storage connectionIn Settings, Maps", "Event storage failing forIn Settings, Webhooks", expect.any(String)]);
    expect(screen.queryByRole("group", { name: "Items" })).toBeNull();
    expect(await screen.findByRole("group", { name: "Items" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /^All results for “storage”/ })).toHaveTextContent(/\d+ in Portal, 2 items$/);
    fireEvent.keyDown(field, { key: "Enter" });
    expect(onGo).toHaveBeenCalledWith("/admin/storage");
  });

  it("finds them while the service does not answer", async () => {
    start(down);
    type("memory");
    expect(await screen.findByText(/The search is currently not available/)).toBeInTheDocument();
    expect(named(screen.getByRole("group", { name: "Portal" }))[0]).toBe("MemoryIn Knowledge");
  });

  it("offers a member nothing of the administration", async () => {
    start(items, { admin: false });
    type("smtp");
    await screen.findByRole("group", { name: "Items" });
    expect(screen.queryByRole("group", { name: "Portal" })).toBeNull();
  });
});

describe("kinds that did not answer (#3699)", () => {
  const missing = (hits: ReturnType<typeof hit>[]) => http.get(SEARCH, () => HttpResponse.json({
    groups: hits.length ? [{ source: "assets", hits }] : [], coverage: hits.length ? [{ source: "assets", matched: hits.length }] : [], failed_sources: ["scripts", "memory"],
  }));
  const said = /^Results are missing from Automations and Memories\./;

  it("are named in the field instead of saying that nothing was found", async () => {
    const sent = start(missing([]));
    type("zebra");
    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(screen.queryByText(/^No results/)).toBeNull();
    const before = sent.length;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(sent.length).toBe(before + 1));
  });

  it("are named in the field below what was found", async () => {
    start(missing([hit("assets", "a1", "Zebra crossing", 1)]));
    type("zebra");
    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(named(screen.getByRole("group", { name: "Items" }))).toHaveLength(1);
  });

  it("are named among all results, with matches and without", async () => {
    start(missing([]));
    show("/search?q=zebra");
    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(screen.queryByText(/^No results/)).toBeNull();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
    cleanup();
    start(missing([hit("assets", "a1", "Zebra crossing", 1)]));
    show("/search?q=zebra");
    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Best matches" })).getAllByRole("listitem").map((r) => r.textContent)).toEqual(["Zebra crossingAsset"]);
  });

  it("are none when everything answered, and nothing was found", async () => {
    start(http.get(SEARCH, () => HttpResponse.json({ groups: [], coverage: [] })));
    show("/search?q=zebraless");
    expect(await screen.findByText(/^No results/)).toBeInTheDocument();
    expect(screen.queryByText(/missing/)).toBeNull();
  });
});

describe("all results", () => {
  it("has every place first, in the types and in the numbers", async () => {
    start(items);
    const go = show("/search?q=storage");
    const card = screen.getByRole("region", { name: "Portal" });
    const places = within(card).getAllByRole("listitem").length;
    expect(places).toBeGreaterThan(5);
    await waitFor(() => expect(screen.getAllByRole("status")[0]).toHaveTextContent(`${places} in Portal, 2 items`));
    const types = screen.getByRole("complementary", { name: "Types" });
    expect(within(types).getByRole("button", { name: new RegExp(`^Portal ?${places}$`) })).toBeInTheDocument();
    expect(within(types).getByRole("button", { name: new RegExp(`^All ?${places + 2}$`) })).toBeInTheDocument();
    expect(card.compareDocumentPosition(screen.getByRole("region", { name: "Best matches" })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByText("Pages")).toBeNull();
    fireEvent.click(within(types).getByRole("button", { name: new RegExp(`^Portal ?${places}$`) }));
    expect(screen.queryByRole("region", { name: "Best matches" })).toBeNull();
    expect(window.location.search).toContain("kind=portal");
    fireEvent.click(within(card).getByRole("link", { name: /^Storage connection/ }));
    expect(go).toHaveBeenCalledWith("/admin/settings/maps#s3_connection");
  });

  it("keeps the server's order, and a call out of the best matches while something better matches (#3589)", async () => {
    const at = (source: string, ref: string, text: string, rank: number, match: string) => ({ ...hit(source, ref, text, 1), rank, match });
    start(http.get(SEARCH, () => HttpResponse.json({
      groups: [
        { source: "assets", hits: [at("assets", "a1", "Zebra crossing", 1, "name"), at("assets", "a2", "Striped roads", 4, "meaning")] },
        { source: "calls", hits: [at("calls", "c1", "Count each zebra", 2, "text"), at("calls", "c2", "List each zebra", 3, "text")] },
      ],
      coverage: [{ source: "assets", matched: 2 }, { source: "calls", matched: 2 }],
    })));
    show("/search?q=zebra");
    const rows = (name: string) => within(screen.getByRole("region", { name })).getAllByRole("listitem").map((r) => r.textContent);
    await screen.findByRole("region", { name: "Best matches" });
    expect(rows("Best matches")).toEqual(["Zebra crossingAsset"]);
    expect(screen.getAllByRole("region").map((r) => r.getAttribute("aria-label")).slice(-2)).toEqual([expect.stringMatching(/call/i), "More in Assets"]);
    expect(rows("More in Assets")).toEqual(["Striped roadsClose in meaning · Asset"]);
  });

  it("keeps them while the service is down, and says so below", async () => {
    start(down);
    show("/search?q=glossary");
    expect(await screen.findByText("Search is currently unavailable", {}, { timeout: 5000 })).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Portal" })).getByRole("link", { name: /^Glossary/ })).toHaveAttribute("href", expect.stringMatching(/\/knowledge\/catalog\/glossary$/));
  });

  it("finds places for somebody whose persona has no search", () => {
    const sent = start(items, { admin: false, portal: { search: false } });
    show("/search?q=trash");
    expect(within(screen.getByRole("region", { name: "Portal" })).getAllByRole("link").map((a) => a.textContent)).toEqual(["TrashIn Assets", "TrashIn Knowledge"]);
    expect(sent).toEqual([]);
  });

  it("says that nothing was found only when there is no place either", async () => {
    start(http.get(SEARCH, () => HttpResponse.json({ groups: [], coverage: [] })));
    show("/search?q=unused");
    await waitFor(() => expect(screen.getAllByRole("status")[0]).toHaveTextContent("1 in Portal, 0 items"));
    expect(screen.queryByText(/^No results/)).toBeNull();
  });
});
