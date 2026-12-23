import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { ApiError } from "@/api/portal/client";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import { mockDuplicateKey, mockMigrationProblem } from "@/mocks/data/migrationFailure";
import { renderWithQuery } from "@/test/applicationHarness";
import { ApplicationEnvironments } from "./ApplicationEnvironments";
import { ApplicationVariables } from "./ApplicationVariables";

const { calls } = vi.hoisted(() => ({
  calls: { promote: vi.fn(), rollback: vi.fn(), add: vi.fn(), set: vi.fn(), del: vi.fn(), remove: vi.fn(), rules: vi.fn() },
}));
vi.mock("@/api/portal/hooks/applicationEnvironments", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/applicationEnvironments")>()),
  usePromoteEnvironment: () => ({ mutate: calls.promote, isPending: false }),
  useRollbackEnvironment: () => ({ mutate: calls.rollback, isPending: false }),
  useAddEnvironment: () => ({ mutate: calls.add, isPending: false }),
  useSetEnvironmentRules: () => ({ mutate: calls.rules, isPending: false }),
  useRemoveEnvironment: () => ({ mutate: calls.remove, isPending: false }),
  useSetVariable: () => ({
    mutate: (v: unknown, o: { onSuccess?: () => void }) => {
      calls.set(v, o);
      o.onSuccess?.();
    },
    isPending: false,
  }),
  useDeleteVariable: () => ({ mutate: calls.del, isPending: false }),
  useApplicationVariables: () => ({
    data: {
      variables: [
        { environment: "", name: "API_BASE", value: "https://sandbox.example.com", updated_by: "", updated_at: "" },
        { environment: "prod", name: "API_BASE", value: "https://pay.example.com", updated_by: "", updated_at: "" },
        { environment: "prod", name: "KEY", value: "{{secret:live}}", updated_by: "", updated_at: "" },
      ],
    },
    error: null,
  }),
}));

vi.mock("@/api/portal/hooks/applicationIdentity", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/applicationIdentity")>()),
  useApplicationIdentity: () => ({
    data: {
      identity_providers: [
        {
          environment: "dev", issuer: "https://auth.example.com/realms/staff", client_id: "shop-dev", client_secret: "s", scopes: ["openid"],
          claim_subject: "sub", claim_email: "email", claim_name: "name", require_verified_email: true, session_seconds: 28800,
          idle_seconds: 3600, updated_at: "",
        },
      ],
      sessions: { dev: 3 },
    },
  }),
  useApplicationSessions: () => ({ data: { sessions: [] }, error: null, isLoading: false }),
  useEndSessions: () => ({ mutate: vi.fn(), isPending: false }),
  useSetIdentityProvider: () => ({ mutate: vi.fn(), isPending: false }),
  useRemoveIdentityProvider: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock("@/api/portal/hooks/sites", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/sites")>()),
  useSites: () => ({ data: { pages_domain: "pages.example.net" } }),
}));

function detail(): ApplicationDetail {
  return {
    application: {
      id: "app_1", name: "shop", description: "", owner_email: "o@example.com", connection: "", schema: "",
      schema_adopted_version: 0, current_release: 6, created_by: "", created_at: "", updated_at: "", parts: [],
      environments: [
        { name: "dev", release: 8, who_may_release: "anyone", released_only: false, updated_by: "jane@example.com", updated_at: "2025-01-01T00:00:00Z" },
        { name: "stage", release: 7, who_may_release: "anyone", released_only: false, updated_by: "", updated_at: "" },
        { name: "prod", release: 6, who_may_release: "people", released_only: true, updated_by: "", updated_at: "" },
      ],
    },
    parts: [], current_release: null, pending: [], problems: [], findings: [], releases: [],
  } as ApplicationDetail;
}

// Environments and variables on the application's page (#2696).
describe("ApplicationEnvironments", () => {
  beforeEach(() => Object.values(calls).forEach((f) => f.mockReset()));

  it("shows each environment's release and address, and promotes one step", () => {
    calls.promote.mockImplementation((_v: unknown, o: { onSuccess?: () => void }) => o.onSuccess?.());
    render(<ApplicationEnvironments detail={detail()} isAdmin />);
    const dev = screen.getByTestId("environment-dev");
    expect(dev.textContent).toContain("Release 8");
    const prod = screen.getByTestId("environment-prod");
    expect(prod.textContent).toContain("Only people may release here. Only the script versions in the release run.");
    // No endpoint in the application: each Address says None, never a placeholder (#2822).
    expect(screen.getByTestId("environment-endpoints-dev").textContent).toBe("None");
    expect(document.body.textContent).not.toContain("/endpoints/…");
    expect(within(prod).queryByRole("button", { name: /Promote/ })).toBeNull();
    fireEvent.click(within(dev).getByRole("button", { name: "Promote dev to stage" }));
    expect(calls.promote).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByTestId("promote-dialog")).getByRole("button", { name: "Promote" }));
    expect(calls.promote).toHaveBeenCalledWith({ environment: "dev" }, expect.anything());
    fireEvent.click(within(prod).getByRole("button", { name: "Roll back prod" }));
    expect(calls.rollback).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Roll back to release 5" }));
    expect(calls.rollback).toHaveBeenCalledWith({ environment: "prod", to_release: 5 }, expect.anything());
  });

  it("asks before a rollback, naming both releases and what happens to the database (#3550)", () => {
    const d = detail();
    d.application.schema = "shop";
    d.releases = [{ number: 5, action: "release", migration_version: 2, changes: {}, note: "Fix the survey link", created_by: "priya@example.com", created_at: "2026-12-18T12:00:00Z", pins: [] }] as unknown as ApplicationDetail["releases"];
    const { rerender } = render(<ApplicationEnvironments detail={d} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Roll back prod" }));
    const dialog = screen.getByRole("dialog", { name: "Roll back prod to release 5?" });
    expect(dialog).toHaveTextContent("shop prod runs release 6 now. It goes back to release 5, made by priya@example.com on");
    expect(dialog).toHaveTextContent("“Fix the survey link”");
    expect(dialog).toHaveTextContent("Database migrations applied since then are reverted if each can be, which can remove data added since.");

    // A release that lands while the question is open does not change what it asks.
    const later = structuredClone(d);
    later.application.environments![2]!.release = 9;
    rerender(<ApplicationEnvironments detail={later} isAdmin />);
    expect(screen.getByRole("dialog", { name: "Roll back prod to release 5?" })).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(calls.rollback).not.toHaveBeenCalled();
  });

  it("says no migration is reverted in a schema the environment shares", () => {
    const d = detail();
    d.application.schema = "shop";
    d.schema = { environments: [{ environment: "stage", schema: "shop", migration_version: 3, pending: [], shared: "prod" }] } as unknown as ApplicationDetail["schema"];
    render(<ApplicationEnvironments detail={d} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Roll back stage" }));
    expect(screen.getByRole("dialog")).toHaveTextContent("Its schema is shared with prod, so no database migration is reverted.");
  });

  it("shows what the database said when a promotion's or a rollback's migration fails", () => {
    const refuse = (stays?: number[]) => (_v: unknown, o: { onError?: (e: unknown) => void }) =>
      o.onError?.(new ApiError(422, "summary", mockMigrationProblem(422, mockDuplicateKey, stays)));
    calls.promote.mockImplementation(refuse([]));
    calls.rollback.mockImplementation(refuse());
    render(<ApplicationEnvironments detail={detail()} isAdmin />);

    fireEvent.click(screen.getByRole("button", { name: "Promote dev to stage" }));
    const dialog = screen.getByTestId("promote-dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Promote" }));
    const box = within(dialog).getByTestId("migration-failure");
    expect(box).toHaveTextContent("Detail: Key (number)=(10442) is duplicated.");
    expect(box).toHaveTextContent("Nothing was promoted. No migration stays applied.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));

    fireEvent.click(screen.getByRole("button", { name: "Roll back prod" }));
    fireEvent.click(screen.getByRole("button", { name: "Roll back to release 5" }));
    expect(screen.getByTestId("migration-failure")).toHaveTextContent("Nothing was rolled back.");
  });

  it("adds an environment before the last", () => {
    render(<ApplicationEnvironments detail={detail()} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Add environment" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "uat" } });
    fireEvent.click(screen.getByRole("radio", { name: "People only" }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Run released versions only/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(calls.add).toHaveBeenCalledWith({ name: "uat", after: "stage", who_may_release: "people", released_only: true }, expect.anything());
  });

  it("changes who may release and what runs, sending only what changed (#2938)", () => {
    const d = detail();
    render(<ApplicationEnvironments detail={d} isAdmin />);
    expect(screen.getByTestId("environment-rules-dev")).toHaveTextContent("Anyone who manages this application may release here. Scripts run their newest version, released or not.");
    expect(within(screen.getByTestId("environment-prod")).getByText("Released versions only")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "prod settings" }));
    expect(screen.getByRole("radio", { name: "People only" })).toBeChecked();
    fireEvent.click(screen.getByRole("checkbox", { name: /Run released versions only/ }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(calls.rules).toHaveBeenCalledWith({ environment: "prod", released_only: false }, expect.anything());
  });

  it("names the handlers that stop when an environment runs released versions only", async () => {
    const d = detail();
    d.application.environments![1] = { ...d.application.environments![1]!, release: 0 };
    d.parts = [{ kind: "script", id: "s1", name: "totals", state: "ok", latest_version: 2 }] as ApplicationDetail["parts"];
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        Response.json({
          add: [], sources: [], max_per_kind: 5,
          handlers: [
            { handler: "h1", kind: "webhook", type: "webhook", name: "totals", enabled: true, event_source: "orders-hook", environment: "stage" },
            { handler: "h2", kind: "webhook", type: "webhook", name: "totals", enabled: true, event_source: "elsewhere" },
            { handler: "h3", kind: "endpoint", type: "endpoint", name: "totals", enabled: false, endpoint: "off" },
          ],
        }),
      ),
    );
    renderWithQuery(<ApplicationEnvironments detail={d} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "stage settings" }));
    expect(screen.queryByTestId("handlers-stopping")).toBeNull();
    fireEvent.click(screen.getByRole("checkbox", { name: /Run released versions only/ }));
    const warning = await screen.findByTestId("handlers-stopping");
    expect(warning).toHaveTextContent("1 handler will stop when you save.");
    expect(warning).toHaveTextContent("totals: Each event of orders-hook");
    expect(warning).not.toHaveTextContent("elsewhere");
    expect(warning).not.toHaveTextContent("/endpoints/off");
    vi.unstubAllGlobals();
  });

  it("shows a reader no controls", () => {
    render(<ApplicationEnvironments detail={detail()} isAdmin={false} />);
    expect(screen.queryByRole("button", { name: /Promote|Roll back|Add environment/ })).toBeNull();
  });
});

// Each environment its own schema (#2709): the schema and sites rows, the
// promote dialog's list, the add dialog's schema, and removal.
function schemaDetail(): ApplicationDetail {
  const d = detail();
  d.application.connection = "app-db";
  d.application.schema = "orders";
  d.application.environments = [
    { name: "dev", release: 8, who_may_release: "anyone", released_only: false, schema: "orders_dev", updated_by: "", updated_at: "" },
    { name: "prod", release: 7, who_may_release: "people", released_only: true, schema: "orders", updated_by: "", updated_at: "" },
  ];
  d.schema = {
    connection: "app-db", schema: "orders", migration_version: 13, released_version: 13, pending: [14], adopted_version: 0,
    run_role: "orders_run", write_role: "",
    environments: [
      { environment: "dev", schema: "orders_dev", migration_version: 14, pending: [] },
      { environment: "prod", schema: "orders", migration_version: 13, pending: [14, 15] },
    ],
  };
  d.site_parts = [
    { part_id: "shop-web/dev", release_mode: "coupled", serves: 31, step: 32, contract: "", compatible: true },
    { part_id: "shop-web/prod", release_mode: "coupled", serves: 29, step: 31, contract: "", compatible: true },
  ];
  const pins = (a: number, b: number, site: number) => [
    { kind: "script" as const, part_id: "s1", version: a },
    { kind: "script" as const, part_id: "s2", version: b },
    { kind: "script" as const, part_id: "s3", version: 1 },
    { kind: "site" as const, part_id: "shop-web/prod", version: site },
  ];
  const rel = (number: number, mv: number, p: ReturnType<typeof pins>) =>
    ({ number, action: "release", migration_version: mv, changes: { parts: [], applied: [], reverted: [] }, created_by: "", created_at: "", pins: p }) as ApplicationDetail["releases"][number];
  d.releases = [rel(8, 14, pins(5, 3, 31)), rel(7, 13, pins(4, 2, 29))];
  return d;
}

describe("ApplicationEnvironments with a schema per environment", () => {
  beforeEach(() => Object.values(calls).forEach((f) => f.mockReset()));

  it("shows the schema each environment runs in and the sites calling it", () => {
    render(<ApplicationEnvironments detail={schemaDetail()} isAdmin={false} />);
    expect(screen.getByTestId("environment-schema-dev").textContent).toBe("orders_devon app-db · migration 14");
    expect(screen.getByTestId("environment-schema-prod").textContent).toContain("orders");
    expect(screen.getByTestId("environment-sites-dev").textContent).toBe("shop-web / dev");
    expect(screen.getByTestId("environment-sites-prod").textContent).toBe("shop-web / prod");
  });

  it("says when environments share a schema", () => {
    const d = schemaDetail();
    d.schema!.environments![0] = { environment: "dev", schema: "orders", migration_version: 13, pending: [], shared: "prod" };
    render(<ApplicationEnvironments detail={d} isAdmin={false} />);
    expect(screen.getByTestId("environment-schema-dev").textContent).toContain("shared with prod");
  });

  it("lists what a promote does before doing it", () => {
    render(<ApplicationEnvironments detail={schemaDetail()} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Promote dev to prod" }));
    const dialog = screen.getByTestId("promote-dialog");
    expect(within(dialog).getByRole("heading", { name: "Promote release 8 to prod" })).toBeInTheDocument();
    expect(dialog.textContent).toContain("prod runs release 7. Promoting release 8:");
    const items = within(screen.getByTestId("promote-list")).getAllByRole("listitem").map((li) => li.textContent);
    expect(items).toEqual(["runs 2 changed scripts in prod", "applies migration 14 to orders", "moves shop-web / prod (coupled) to release 31"]);
    expect(dialog.textContent).toContain("Data is not copied. prod keeps its variables and its schema's rows; dev keeps its own.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Promote" }));
    expect(calls.promote).toHaveBeenCalledWith({ environment: "dev" }, expect.anything());
  });

  it("adds an environment with the schema it runs in, defaulting to <schema>_<name>", () => {
    render(<ApplicationEnvironments detail={schemaDetail()} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Add environment" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "qa-2" } });
    const schema = screen.getByLabelText("Schema");
    expect(schema).toHaveAttribute("placeholder", "orders_qa_2");
    expect(screen.getByText("On app-db, with its own run role. Built from prod's structure, with no rows.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(calls.add).toHaveBeenLastCalledWith({ name: "qa-2", after: "dev", who_may_release: "anyone", released_only: false }, expect.anything());
    fireEvent.change(screen.getByLabelText("Schema"), { target: { value: "orders_qa" } });
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(calls.add).toHaveBeenLastCalledWith({ name: "qa-2", after: "dev", who_may_release: "anyone", released_only: false, schema: "orders_qa" }, expect.anything());
  });

  it("gives an application holding no schema no schema field", () => {
    render(<ApplicationEnvironments detail={detail()} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Add environment" }));
    expect(screen.queryByLabelText("Schema")).toBeNull();
  });

  it("removes an environment, saying its own schema is kept, and shows a refusal", () => {
    calls.remove.mockImplementation((_i: unknown, o: { onError: (e: Error) => void }) =>
      o.onError(new Error("dev can't be removed: site part shop-web/dev calls it. Remove that site part first")),
    );
    render(<ApplicationEnvironments detail={schemaDetail()} isAdmin />);
    expect(within(screen.getByTestId("environment-prod")).queryByRole("button", { name: "Remove prod" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Remove dev" }));
    expect(screen.getByText(/The schema orders_dev is kept until an administrator drops it\./)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    expect(calls.remove).toHaveBeenCalledWith({ environment: "dev" }, expect.anything());
    expect(screen.getByText("dev can't be removed: site part shop-web/dev calls it. Remove that site part first")).toBeInTheDocument();
  });

  it("shows the prepare banner and holds Add environment while files name the schema", () => {
    const d = schemaDetail();
    d.application.environments = [d.application.environments![1]!];
    d.prepare = { scripts: 41, libraries: 2, migrations: 3 };
    render(<ApplicationEnvironments detail={d} isAdmin />);
    expect(screen.getByTestId("prepare-banner").textContent).toContain(
      "shop runs in prod only. 41 scripts, 2 libraries and 3 pending migrations name the schema orders or its roles.",
    );
    expect(screen.getByRole("button", { name: "Add environment" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Review the change" })).toBeInTheDocument();
  });
});

describe("ApplicationVariables", () => {
  beforeEach(() => Object.values(calls).forEach((f) => f.mockReset()));

  it("lays the values out by environment, defaults inherited and secret references shown as written", () => {
    render(<ApplicationVariables detail={detail()} canEdit />);
    const table = screen.getByTestId("application-variables");
    const row = within(table).getByText("API_BASE").closest("tr")!;
    expect(row.textContent).toContain("https://sandbox.example.com");
    expect(row.textContent).toContain("default");
    expect(row.textContent).toContain("https://pay.example.com");
    expect(within(table).getByText("{{secret:live}}")).toBeInTheDocument();
  });

  it("sets a value for one environment and falls back to the default", () => {
    render(<ApplicationVariables detail={detail()} canEdit />);
    fireEvent.click(screen.getByRole("button", { name: "Edit API_BASE for prod" }));
    fireEvent.change(screen.getByLabelText("Value"), { target: { value: "https://new.example.com" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(calls.set).toHaveBeenCalledWith(
      { name: "API_BASE", environment: "prod", value: "https://new.example.com" },
      expect.anything(),
    );
    fireEvent.click(screen.getByRole("button", { name: "Edit API_BASE for prod" }));
    fireEvent.click(screen.getByRole("button", { name: "Use the default for prod" }));
    expect(calls.del).toHaveBeenCalledWith({ name: "API_BASE", environment: "prod" }, expect.anything());
  });

  it("is not shown to someone who may not edit the application", () => {
    render(<ApplicationVariables detail={detail()} canEdit={false} />);
    expect(screen.queryByTestId("application-variables")).toBeNull();
  });
});

// Where each environment's endpoints answer (#2822).
describe("ApplicationEnvironments addresses", () => {
  function withEndpoints(): ApplicationDetail {
    const d = detail();
    d.endpoints = {
      dev: [{ name: "research", script: "research-api", methods: ["GET"], auth_mode: "public", path: "/{route...}", urls: ["https://p.example.com/environments/dev/endpoints/research/{route...}"] }],
      stage: [],
      prod: [
        {
          name: "research", script: "research-api", methods: ["GET"], auth_mode: "public", path: "/{route...}",
          urls: ["https://p.example.com/endpoints/research/{route...}", "https://shop.pages.example.net", "https://www.example.com/endpoints/research/{route...}"],
        },
        { name: "orders", script: "orders-api", methods: ["GET", "POST"], auth_mode: "authenticated", path: "", urls: ["https://p.example.com/endpoints/orders"] },
      ],
    };
    return d;
  }

  it("lists every URL each endpoint answers at, each copyable", () => {
    render(<ApplicationEnvironments detail={withEndpoints()} isAdmin={false} />);
    const prod = screen.getByTestId("environment-endpoints-prod");
    expect(prod.textContent).toContain("https://p.example.com/endpoints/research/{route...}");
    expect(prod.textContent).toContain("https://shop.pages.example.net");
    expect(prod.textContent).toContain("https://www.example.com/endpoints/research/{route...}");
    expect(prod.textContent).toContain("orders · GET, POST · orders-api");
    expect(within(prod).getAllByRole("button", { name: /^Copy https:/ })).toHaveLength(4);
    expect(screen.getByTestId("environment-endpoints-dev").textContent).toContain("/environments/dev/endpoints/research/");
    expect(screen.getByTestId("environment-endpoints-stage").textContent).toBe("None");
    expect(document.body.textContent).not.toContain("/endpoints/…");
  });
});

// #2878: each environment card says how people sign in, to the owner and
// administrators: an identity provider with its sessions, or platform sign-in.
describe("ApplicationEnvironments sign-in (#2878)", () => {
  it("shows the provider and its sessions, or platform sign-in, and opens the dialog", () => {
    render(<ApplicationEnvironments detail={detail()} isAdmin canEdit />);
    const dev = screen.getByTestId("environment-signin-dev");
    expect(within(dev).getByText("auth.example.com/realms/staff · client shop-dev")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "3 active" })).toBeInTheDocument();
    const stage = screen.getByTestId("environment-signin-stage");
    expect(within(stage).getByText("Platform sign-in")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "3 active" }));
    expect(screen.getByTestId("sessions-dialog")).toBeInTheDocument();
  });

  it("opens the identity provider dialog from an environment with none", () => {
    render(<ApplicationEnvironments detail={detail()} isAdmin canEdit />);
    fireEvent.click(within(screen.getByTestId("environment-signin-stage")).getByRole("button", { name: "Set identity provider" }));
    expect(screen.getByTestId("identity-provider-dialog")).toBeInTheDocument();
  });

  it("shows no sign-in row to someone who does not edit the application", () => {
    render(<ApplicationEnvironments detail={detail()} isAdmin={false} canEdit={false} />);
    expect(screen.queryByTestId("environment-signin-dev")).not.toBeInTheDocument();
  });
});

// Moving an environment that shares its schema onto one of its own (#3151).
describe("ApplicationEnvironments move to its own schema", () => {
  beforeEach(() => Object.values(calls).forEach((f) => f.mockReset()));
  const shared = () => {
    const d = schemaDetail();
    d.schema!.environments![0] = { environment: "dev", schema: "orders", migration_version: 6, pending: [], shared: "prod" };
    d.schema!.environments![1] = { ...d.schema!.environments![1]!, schema: "orders", shared: "dev" };
    return d;
  };

  it("offers the move on a sharing environment other than the last, to an administrator", () => {
    render(<ApplicationEnvironments detail={shared()} isAdmin />);
    expect(within(screen.getByTestId("environment-schema-dev")).getByRole("button", { name: "Move to its own schema" })).toBeInTheDocument();
    expect(within(screen.getByTestId("environment-schema-prod")).queryByRole("button")).not.toBeInTheDocument();
    render(<ApplicationEnvironments detail={schemaDetail()} isAdmin />);
    expect(screen.getAllByRole("button", { name: "Move to its own schema" })).toHaveLength(1);
  });

  it("shows no move to someone who does not administer it", () => {
    render(<ApplicationEnvironments detail={shared()} isAdmin={false} />);
    expect(screen.queryByRole("button", { name: "Move to its own schema" })).not.toBeInTheDocument();
  });

  it("says what the move does and sends own_schema", () => {
    render(<ApplicationEnvironments detail={shared()} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Move to its own schema" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByRole("heading", { name: "Move dev to its own schema?" })).toBeInTheDocument();
    expect(dialog.textContent).toContain(
      "dev gets the schema orders_dev, built from the application's 6 migrations, with its own run role. The rows in orders stay there with prod. dev starts with empty tables.",
    );
    expect(dialog.textContent).toContain("A release or a script of dev that is running now is not affected; the next one uses the new schema.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Move to its own schema" }));
    expect(calls.rules).toHaveBeenCalledWith({ environment: "dev", own_schema: true }, expect.anything());
  });

  it("shows a refusal in the dialog", () => {
    calls.rules.mockImplementation((_v: unknown, o: { onError: (e: unknown) => void }) =>
      o.onError(new Error("dev was not moved: a job of dev is running (nightly-sync, started 2026-12-17 02:00 UTC). Move it when the job finishes")),
    );
    render(<ApplicationEnvironments detail={shared()} isAdmin />);
    fireEvent.click(screen.getByRole("button", { name: "Move to its own schema" }));
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Move to its own schema" }));
    const alert = within(dialog).getByRole("alert");
    expect(alert.textContent).toContain("dev was not moved");
    expect(alert.textContent).toContain("A job of dev is running (nightly-sync, started 2026-12-17 02:00 UTC). Move it when the job finishes.");
  });

  // #3244: the only environment runs each save at once; the last of several
  // runs what its release holds, and a release the platform pinned says why.
  it("says what reaches the only environment and the last of several", () => {
    const one = detail();
    one.application.environments = [{ name: "prod", release: 0, who_may_release: "anyone", released_only: false, updated_by: "", updated_at: "" }];
    const { unmount } = render(<ApplicationEnvironments detail={one} isAdmin />);
    expect(screen.getByTestId("environment-rules-prod")).toHaveTextContent(
      "Anyone who manages this application may release here. While prod is the only environment, each save runs here at once.",
    );
    unmount();

    const two = detail();
    two.application.environments = [
      { name: "dev", release: 0, who_may_release: "anyone", released_only: false, updated_by: "", updated_at: "" },
      { name: "prod", release: 1, who_may_release: "people", released_only: false, updated_by: "platform", updated_at: "" },
    ];
    two.releases = [
      {
        number: 1, action: "pin", migration_version: 0, changes: { parts: [], applied: [], reverted: [] }, created_by: "platform", created_at: "",
        note: "Made by the platform when environment dev was added, to keep prod running what it ran.", pins: [],
      },
    ];
    two.script_parts = [
      { id: "s1", state: "ok", name: "survey-sender", latest_version: 9, pinned: { prod: 8 } },
      { id: "s2", state: "ok", name: "weekly-sales", latest_version: 3, pinned: { prod: 3 } },
      { id: "s3", state: "deleted", latest_version: null, pinned: { prod: 2 } },
    ];
    render(<ApplicationEnvironments detail={two} isAdmin />);
    expect(screen.getByTestId("environment-rules-prod")).toHaveTextContent("Only people may release here. A save runs here once a release holds it.");
    expect(screen.getByTestId("environment-rules-dev")).toHaveTextContent("Scripts run their newest version, released or not.");
    expect(screen.getByTestId("environment-runs-prod").textContent).toBe("survey-sender v8,weekly-sales v3");
    expect(screen.queryByTestId("environment-runs-dev")).toBeNull();
    expect(screen.getByTestId("environment-pinned-prod")).toHaveTextContent(
      "Release 1: Made by the platform when environment dev was added, to keep prod running what it ran. It holds the versions prod ran at that moment, so nothing it runs changed.",
    );
  });
});
