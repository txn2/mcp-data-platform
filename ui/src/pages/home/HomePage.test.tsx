import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { inboxHandlers } from "@/mocks/handlers/inbox";
import { libraryHandlers } from "@/mocks/handlers/library";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { HomePage } from "./HomePage";

const API = "/api/v1/portal";
const SITES = [
  { site: "store-finder", environment: "prod", address: "https://stores.example.com/", online: true },
  { site: "shift-board", environment: "prod", address: "https://shifts.example.com/", online: false, owner_email: "lisa.chang@example.com" },
  { site: "spring", environment: "prod", address: "", online: true },
  { site: "old-tool", environment: "qa", address: "javascript:alert(1)", online: true },
];
const sites = (environments: object[]) => http.get(`${API}/shared-sites`, () => HttpResponse.json({ environments }));
const DRAFTS = http.get(`${API}/assets/list`, () => HttpResponse.json({ items: [{ id: "ast-002", name: "Sales Pipeline Chart", updated_at: "2026-01-05T10:00:00Z" }], total: 7 }));
const none = [
  http.get(`${API}/waiting`, () => HttpResponse.json({ data: [], total: 0, kinds: {}, unavailable: [] })),
  http.get(`${API}/recents`, () => HttpResponse.json({ items: [] })),
  http.get(`${API}/favorites`, () => HttpResponse.json({ items: [] })),
  http.get(`${API}/assets/list`, () => HttpResponse.json({ items: [], total: 0 })),
  sites([]),
];

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function open(...first: HttpHandler[]) {
  const sent = serve(...first, sites(SITES), DRAFTS, ...inboxHandlers, ...libraryHandlers, ...sharedHandlers);
  renderAt("/", (at) => <HomePage onNavigate={at.onNavigate} />);
  return sent;
}
const part = (name: string) => screen.findByRole("region", { name });
const row = async (region: string, name: RegExp) => within(await part(region)).findByRole("link", { name });

it("lists five things that wait, says why, and opens each where it is answered", async () => {
  open();
  const calls = await row("Waiting for you", /Allow 5 more “addSubscribers” calls/);
  await waitFor(() => expect(calls).toHaveTextContent("Approval · Jennifer Martinez requests your approval"));
  expect(calls).toHaveAttribute("href", expect.stringMatching(/\/approvals\/apr_call_subscribers$/));
  const access = await row("Waiting for you", /wants to edit it/);
  expect(access).toHaveAttribute("href", expect.stringMatching(/\/feedback\?open=access_request-ar-1#waiting$/));
  expect(within(await part("Waiting for you")).getAllByRole("listitem")).toHaveLength(5);
  fireEvent.click(within(await part("Waiting for you")).getByRole("link", { name: /more in your Inbox$/ }));
  expect(window.location.pathname + window.location.hash).toMatch(/\/feedback#waiting$/);
});

it("says whose an item is, and leads back to it", async () => {
  open();
  expect(await row("Recently opened", /Q4 Revenue Dashboard/)).toHaveTextContent(/Yours · changed/);
  await waitFor(async () => expect(await row("Recently opened", /Sales Pipeline Chart/)).toHaveTextContent("Lisa Chang"));
  expect(await row("Recently opened", /Q4 Performance Review/)).toHaveTextContent(/Yours · \d+ assets/);
  expect(await row("Recently opened", /a view of Assets/)).toHaveAttribute("href", expect.stringContaining("/views/"));
  expect(await row("Drafts", /6 more drafts/)).toHaveAttribute("href", expect.stringContaining("f.scope=mine&f.status=draft"));
  fireEvent.click(await row("Drafts", /Sales Pipeline Chart/));
  expect(window.location.pathname).toMatch(/\/assets\/ast-002$/);
});

it("shows all favorites on request, and brings the cursor to the first new one", async () => {
  open();
  const favorites = await part("Favorites");
  fireEvent.click(await within(favorites).findByRole("button", { name: "Show 2 more" }));
  const rows = within(favorites).getAllByRole("link");
  expect(rows).toHaveLength(10);
  await waitFor(() => expect(rows[8]).toHaveFocus());
  fireEvent.click(within(favorites).getByRole("button", { name: "Show fewer" }));
  expect(within(favorites).getAllByRole("link")).toHaveLength(8);
});

it("opens a shared site in a new tab, and says what is wrong with one that does not open", async () => {
  open();
  const link = await row("Sites shared with you", /store-finder/);
  expect(link).toHaveAttribute("href", "https://stores.example.com/");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  const region = await part("Sites shared with you");
  await waitFor(() => expect(region).toHaveTextContent("Contact Lisa Chang for details."));
  expect(region).toHaveTextContent("The owner is still setting up this site.");
  // An address that is no website is never a link.
  expect(within(region).getAllByRole("link")).toHaveLength(1);
});

it("keeps the other parts when one does not load, and tries that one again", async () => {
  let broken = true;
  open(http.get(`${API}/favorites`, () => (broken ? HttpResponse.json({ detail: "x" }, { status: 500 }) : undefined)));
  const favorites = await part("Favorites");
  expect(await within(favorites).findByText("Favorites could not be loaded")).toBeInTheDocument();
  expect(favorites).toHaveTextContent("Try again in a moment.");
  expect(await row("Recently opened", /Q4 Revenue Dashboard/)).toBeInTheDocument();
  broken = false;
  fireEvent.click(within(favorites).getByRole("button", { name: "Try again" }));
  expect(within(favorites).getByRole("heading")).toHaveFocus();
  expect(await within(favorites).findByRole("link", { name: /Q4 Revenue Dashboard/ })).toBeInTheDocument();
});

it("says when some of what waits could not be read", async () => {
  open(http.get(`${API}/waiting`, () => HttpResponse.json({ data: [], total: 0, kinds: {}, unavailable: ["feedback", "mention", "insight"] })));
  expect(await screen.findByText("Feedback, Mentions and Insights could not be loaded. Open your Inbox to see everything.")).toBeInTheDocument();
  expect(screen.queryByText("Nothing is waiting for you.")).toBeNull();
});

it("offers a first step to somebody who has nothing here", async () => {
  open(...none);
  fireEvent.click(await screen.findByRole("button", { name: "Go to Assets" }));
  expect(window.location.pathname).toMatch(/\/assets$/);
});

it("says what each empty part is for", async () => {
  open(...none.slice(0, 1), ...none.slice(3));
  expect(await screen.findByText("Nothing is waiting for you.")).toBeInTheDocument();
  expect(await screen.findByText("No drafts. Assets you mark as a draft appear here.")).toBeInTheDocument();
  expect(screen.queryByRole("region", { name: "Sites shared with you" })).toBeNull();
});

it("tells a guest that nothing is shared, and asks for no drafts", async () => {
  useAuthStore.setState({ user: { user_id: "u", email: "guest@example.org", roles: [], is_admin: false, portal: { assets: "shared", external: true } } });
  const sent = open(...none);
  expect(await screen.findByText("Nothing has been shared with you")).toBeInTheDocument();
  expect(sent.some((s) => s.path.includes("/assets/list"))).toBe(false);
});
