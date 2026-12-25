import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useAuthStore } from "@/stores/auth";
import { AdminOnlyNotice, PageNotFound, SectionHiddenNotice } from "./RouteFallbacks";

const USER = { user_id: "u1", email: "sam@example.com", roles: [], is_admin: false };
const HIT = { text: "Weekly sales by store\nTotals for each store", source: "assets", ref: "a1", reference: "mcp:asset:a1", score: 1 };
const answer = (groups: unknown[]) => new Response(JSON.stringify({ groups, coverage: [] }), { status: 200 });

let fetched: ReturnType<typeof vi.fn>;
const asked = () => fetched.mock.calls.map(([url]) => new URL(String(url), "http://portal.test")).filter((u) => u.pathname.endsWith("/search")).map((u) => u.searchParams.get("q"));

beforeEach(() => {
  fetched = vi.fn(async () => answer([{ source: "assets", hits: [HIT] }]));
  vi.stubGlobal("fetch", fetched);
  useAuthStore.setState({ user: USER, authMethod: "cookie", loading: false, sessionExpired: false });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useAuthStore.setState({ user: null, authMethod: null, loading: true, sessionExpired: false });
});

function open(route: string) {
  const onNavigate = vi.fn();
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={queries}><PageNotFound route={route} onNavigate={onNavigate} /></QueryClientProvider>);
  return onNavigate;
}

describe("PageNotFound", () => {
  it("shows the address, the section it nearly spells, and what its words find", async () => {
    const onNavigate = open("/asets/9f31c2aa-weekly-sales");
    expect(screen.getByText(/\/asets\/9f31c2aa-weekly-sales$/)).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole("group", { name: "Did you mean" })).getByRole("link", { name: "Assets" }));
    expect(onNavigate).toHaveBeenCalledWith("/assets");

    fireEvent.click(await screen.findByRole("link", { name: /Weekly sales by store/ }));
    expect(asked()).toEqual(["weekly sales"]);
    expect(onNavigate).toHaveBeenLastCalledWith("/assets/a1");
    fireEvent.click(screen.getByRole("link", { name: "All results" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/search?q=weekly%20sales");
  });

  it("searches for nothing when the address has no words, and offers no section it does not resemble", async () => {
    open("/nonesuch");
    expect(screen.getByText("Type two letters or more.")).toBeInTheDocument();
    expect(screen.queryByText("Did you mean")).not.toBeInTheDocument();
    await new Promise((done) => setTimeout(done, 350));
    expect(asked()).toEqual([]);
  });

  it("does not name a section the person does not have", () => {
    useAuthStore.setState({ user: { ...USER, portal: { automations: false } as never } });
    open("/automation/daily");
    expect(screen.queryByText("Did you mean")).not.toBeInTheDocument();
  });

  it("says when nothing matches, and when the search failed, and tries again", async () => {
    fetched.mockImplementation(async () => answer([]));
    open("/asets/weekly");
    expect(await screen.findByText("Nothing you can open matches “weekly”. Try other words.")).toBeInTheDocument();

    fetched.mockImplementation(async () => new Response("{}", { status: 500 }));
    fireEvent.change(screen.getByLabelText("Look for it", { selector: "input" }), { target: { value: "store" } });
    expect(await screen.findByRole("alert")).toHaveTextContent("The search does not answer just now.");
    fetched.mockImplementation(async () => answer([{ source: "assets", hits: [HIT] }]));
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("link", { name: /Weekly sales by store/ })).toBeInTheDocument();
    expect(screen.getByLabelText("Look for it", { selector: "input" })).toHaveFocus();
  });

  it("goes home inside the portal, and leaves a new tab to the browser", () => {
    const onNavigate = open("/nonesuch");
    const home = screen.getByRole("link", { name: "Go to Home" });
    home.addEventListener("click", (e) => e.preventDefault());
    fireEvent.click(home, { metaKey: true });
    expect(onNavigate).not.toHaveBeenCalled();
    fireEvent.click(home);
    expect(onNavigate).toHaveBeenCalledWith("/");
  });
});

describe("AdminOnlyNotice", () => {
  it("offers Home and another account, and names no page", () => {
    const logout = vi.fn();
    const before = useAuthStore.getState().logout;
    useAuthStore.setState({ logout });
    render(<AdminOnlyNotice />);
    expect(screen.getByRole("heading", { name: "Only administrators can open this page" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Use another account" }));
    expect(logout).toHaveBeenCalledTimes(1);
    useAuthStore.setState({ logout: before });
  });
});

describe("SectionHiddenNotice", () => {
  const PAGE = { has_access: false, owner_email: "", asked_today: 0, can_ask: true };
  const sent: { url: string; body: unknown }[] = [];
  const answers = (portal: object) =>
    fetched.mockImplementation(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST") sent.push({ url: String(url), body: JSON.parse(String(init.body)) as unknown });
      return new Response(JSON.stringify(String(url).includes("/access-requests/") ? PAGE : { ...USER, portal }), { status: 200 });
    });
  const show = (section: string, path: string, portal: object) => {
    useAuthStore.setState({ user: { ...USER, portal: portal as never } });
    answers(portal);
    const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={queries}><SectionHiddenNotice section={section} path={path} /></QueryClientProvider>);
  };
  const look = async () => fireEvent.click(await screen.findByRole("button", { name: "Look again" }));
  beforeEach(() => { sent.length = 0; });

  it("looks again, and goes in only when the person goes on", async () => {
    show("Automations", "/automations", { automations: false });
    await look();
    expect(await screen.findByText("Looked just now: no change.")).toBeInTheDocument();

    answers({ automations: true });
    await look();
    fireEvent.click(await screen.findByRole("button", { name: "Go on" }));
    await waitFor(() => expect(useAuthStore.getState().user?.portal).toMatchObject({ automations: true }));
  });

  it.each([["Scratch tables", "/scratch-tables", "scratch_tables"], ["Applications", "/applications", "automations"], ["Prompts", "/prompts", "prompts"]])("asks for %s by the name that the server has for it", async (section, path, asked) => {
    show(section, path, { [asked]: false });
    fireEvent.click(await screen.findByRole("button", { name: "Ask for access" }));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]!.body).toEqual({ section: asked });
  });

  it("lets a person from outside ask for more access, without a section", async () => {
    show("Prompts", "/prompts", { prompts: false, external: true });
    fireEvent.change(await screen.findByLabelText(/^What do you need, and for what\?/), { target: { value: "The prompts." } });
    fireEvent.click(screen.getByRole("button", { name: "Send the request" }));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]!.body).toEqual({ message: "The prompts.", wanted: undefined });
  });
});
