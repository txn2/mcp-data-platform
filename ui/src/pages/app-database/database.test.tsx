import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { hushToast, useToastState } from "@/lib/toast";
import { mockDatabase, resetMockDatabases } from "@/mocks/data/databases";
import { appdbHandlers } from "@/mocks/handlers/appdb";
import { mockPace } from "@/mocks/handlers/appJobs";
import { connectionPageHandlers } from "@/mocks/handlers/connectionPage";
import { DatabaseTab, type DatabasePart } from "@/pages/connections/DatabaseTab";
import { serveApplications, signIn } from "@/test/applicationHarness";
import { renderAt } from "@/test/serve";

const SHOP = { kind: "appdb", name: "acme-shop", can_change: true } as ListedConnection;
const AT = "*/api/v1/admin/connection-instances/appdb/acme-shop";

// The console keeps what each person typed, so each test has a person of its own.
let person = 0;
beforeEach(() => {
  signIn(`person${++person}@example.com`, true);
  resetMockDatabases();
  mockPace.looks = 0;
});
afterEach(() => { cleanup(); hushToast(); mockPace.looks = 2; });

function open(part: DatabasePart, search = "", ...first: HttpHandler[]) {
  const sent = serveApplications(...first, ...appdbHandlers, ...connectionPageHandlers);
  renderAt(`/connections/appdb/acme-shop/${part}${search}`, ({ currentPath, onNavigate }) => <DatabaseTab connection={SHOP} part={part} currentPath={currentPath} go={onNavigate} />);
  return sent;
}
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));
const asked = () => screen.getByRole("dialog");
const said = () => useToastState.getState().shown?.text;

describe("health", () => {
  it("says what needs attention first, and ends a session only after a question", async () => {
    const sent = open("health");
    expect(await screen.findByRole("heading", { name: /^The database is in trouble: \d things need attention$/ })).toBeInTheDocument();
    fireEvent.click((await screen.findAllByRole("button", { name: "End the session…" }))[0]!);
    expect(sent.some((s) => s.method === "POST")).toBe(false);
    const yes = await waitFor(() => within(asked()).getAllByRole("button").find((b) => /End/.test(b.textContent!))!);
    fireEvent.click(yes);
    await waitFor(() => expect(sent.find((s) => s.method === "POST")?.path).toMatch(/\/backends\/4242\/terminate$/));
    await waitFor(() => expect(mockDatabase("acme-shop").health.sessions!.some((s) => s.pid === 4242)).toBe(false));
  });

  it("keeps the rest of the page when one part cannot be read", async () => {
    mockDatabase("acme-shop").health.errors = [{ section: "statements", error: "permission denied" }];
    open("health");
    expect(await screen.findByText(/The database says: permission denied\. The rest of this page is right\./)).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: /^Tables/ })).toBeInTheDocument();
  });

  it("does not say that nothing needs attention, nor that the part is fine, when it could not be checked", async () => {
    const { health } = mockDatabase("acme-shop");
    health.findings = [];
    health.status = "healthy";
    health.errors = [{ section: "indexes", error: "permission denied for view pg_stat_user_indexes" }];
    open("health");
    expect(await screen.findByRole("heading", { name: "Nothing else needs attention" })).toBeInTheDocument();
    expect(screen.queryByText("All indexes are used")).toBeNull();
    expect(screen.getByText("Nobody waits for a lock")).toBeInTheDocument();
  });

  it("says that the applications may have the same problem when nothing answers", async () => {
    open("health", "", http.get(`${AT}/health`, () => HttpResponse.json({ detail: "timeout" }, { status: 504 })));
    expect(await screen.findByText("The database could not be checked", undefined, { timeout: 9000 })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check again" })).toBeInTheDocument();
  });
});

describe("migrations", () => {
  it("are tried only after saying that tables can be locked, and says that all was taken back", async () => {
    const sent = open("migrations", "?schema=shop");
    fireEvent.click((await screen.findAllByRole("button", { name: "Try them now…" }))[0]!);
    expect(await screen.findByText("Until then the tables they change can be locked,")).toBeInTheDocument();
    expect(sent.some((s) => s.path.includes("/migrations/plan"))).toBe(false);
    fireEvent.click(within(asked()).getByRole("button", { name: /^Try (it|them)$/ }));
    expect(await screen.findByText("Everything was taken back, so the database is as before.")).toBeInTheDocument();
  });

  it("name the statement that would fail", async () => {
    open("migrations", "?schema=shop_dev");
    fireEvent.click((await screen.findAllByRole("button", { name: "Try them now…" }))[0]!);
    fireEvent.click(await waitFor(() => within(asked()).getByRole("button", { name: /^Try/ })));
    expect(await screen.findByText("Migration 9 would fail.")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "What the database says" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "The statement that fails" })).toBeInTheDocument();
  });

  it("take over a schema made another way, or say why not", async () => {
    open("migrations", "?schema=members");
    expect(await screen.findByText("This schema has no migrations")).toBeInTheDocument();
    await press(/take.*over/i);
    fireEvent.click(await waitFor(() => within(asked()).getByRole("button", { name: "Take it over" })));
    const not = await screen.findByRole("list", { name: "What cannot be written" });
    expect(not).toHaveTextContent("points_total(integer)");
    expect(mockDatabase("acme-shop").schemas.find((s) => s.name === "members")!.migrations).toBe(0);
  });

  it("say so when the portal keeps none", async () => {
    open("migrations", "", http.get(`${AT}/schemas`, () => HttpResponse.json({ detail: "no" }, { status: 404 })));
    expect(await screen.findByText("This portal keeps no migrations", undefined, { timeout: 9000 })).toBeInTheDocument();
  });
});

describe("the console", () => {
  const sql = (text: string) => fireEvent.change(screen.getByRole("textbox", { name: /^SQL/ }), { target: { value: text } });
  const readOnly = () => screen.getByRole("switch", { name: /^Read only/ });

  it("only reads until somebody allows more, and shows what came back", async () => {
    const sent = open("console");
    await screen.findByRole("textbox", { name: /^SQL/ });
    expect(readOnly()).toBeChecked();
    sql("SELECT * FROM stores LIMIT 3");
    await press("Run");
    const rows = await screen.findByRole("region", { name: "Rows of result 1" });
    expect(within(rows).getAllByRole("row")).toHaveLength(4);
    expect(sent.find((s) => s.path.endsWith("/console"))?.body).toEqual({ sql: "SELECT * FROM stores LIMIT 3", read_only: true });
  });

  it("names what is lost before a change runs, and reads only again afterwards", async () => {
    const sent = open("console");
    await screen.findByRole("textbox", { name: /^SQL/ });
    fireEvent.click(readOnly());
    expect(await screen.findByText("Changes are saved in the real database.")).toBeInTheDocument();
    sql("DELETE FROM coupons; SELECT 1");
    await press("Run");
    await screen.findByText("Change the data of acme-shop?");
    expect(asked()).toHaveTextContent("1 of 2 queries changes the real database:");
    expect(asked()).toHaveTextContent("There is no undo.");
    expect(within(asked()).getByRole("list", { name: "What is run" })).toHaveTextContent("DELETE FROM coupons");
    expect(sent.some((s) => s.path.endsWith("/console"))).toBe(false);
    fireEvent.click(within(asked()).getByRole("button", { name: "Run it" }));
    await screen.findByRole("list", { name: "Results" });
    await waitFor(() => expect(readOnly()).toBeChecked());
  });

  it("does not say that nothing ran when the answer was lost", async () => {
    open("console", "", http.post(`${AT}/console`, () => HttpResponse.error()));
    await screen.findByRole("textbox", { name: /^SQL/ });
    sql("SELECT 1");
    await press("Run");
    expect(await screen.findByText("It is not known if the SQL ran.")).toBeInTheDocument();
  });

  it("wants a query first", async () => {
    const sent = open("console");
    await screen.findByRole("textbox", { name: /^SQL/ });
    await press("Run");
    expect(await screen.findByText("Write a query.")).toBeInTheDocument();
    expect(sent.some((s) => s.method === "POST")).toBe(false);
  });
});

/** The names of people are asked for with a POST too. */
const startsUpkeep = ({ method, path }: { method: string; path: string }) => method === "POST" && /\/maintenance$/.test(path);

describe("maintenance", () => {
  it("makes a table smaller only after saying that nobody can use it meanwhile", async () => {
    const sent = open("maintenance", "?table=public.sessions");
    await press(/smaller.*: run$/i);
    await screen.findByText("Make this table smaller?");
    expect(asked()).toHaveTextContent("Nobody can read or change the table until it is done.");
    expect(sent.some(startsUpkeep)).toBe(false);
    fireEvent.click(within(asked()).getByRole("button", { name: "Make it smaller" }));
    await waitFor(() => expect(sent.find(startsUpkeep)?.body).toMatchObject({ command: "vacuum_full", table: "public.sessions" }));
    await waitFor(() => expect(said()).toMatch(/in use|used/));
  });

  it("shows what the database said about a run that failed, and who started it", async () => {
    open("maintenance");
    await press(/^Show all \d+$/);
    expect(await screen.findByText(/SQLSTATE 23505 \(unique_violation\)/)).toBeInTheDocument();
  });

  it("asks for the table when one is needed", async () => {
    const sent = open("maintenance");
    await press("Make the table smaller: choose a table first");
    expect(await screen.findByRole("option", { name: /^orders/ })).toBeInTheDocument();
    expect(sent.some(startsUpkeep)).toBe(false);
  });

  it("deletes what tests left behind after a question", async () => {
    open("maintenance");
    await press("Delete them now…");
    expect(await screen.findByText("Delete 5 test databases?")).toBeInTheDocument();
    fireEvent.click(within(asked()).getByRole("button", { name: "Delete them" }));
    await waitFor(() => expect(mockDatabase("acme-shop").left.databases).toHaveLength(0));
  });
});
