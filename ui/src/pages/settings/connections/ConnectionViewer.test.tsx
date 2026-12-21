import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import type { EffectiveConnection } from "@/api/admin/types";
import { ConnectionViewer } from "./ConnectionViewer";

function connection(over: Partial<EffectiveConnection> = {}): EffectiveConnection {
  return {
    kind: "trino",
    name: "acme-warehouse",
    connection: "acme-warehouse",
    source: "both",
    tools: ["trino_query"],
    config: { host: "trino.internal:8080" },
    ...over,
  };
}

function renderViewer(conn: EffectiveConnection, onNavigate: (path: string) => void = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <ConnectionViewer
        connection={conn}
        isReadOnly={false}
        onEdit={vi.fn()}
        onDeleted={vi.fn()}
        onNavigate={onNavigate}
      />
    </QueryClientProvider>,
  );
}

// Only an application database runs statements under these limits (#3165).
describe("ConnectionViewer statement limits", () => {
  const limits = {
    statement_timeout_seconds: 30,
    statement_timeout_source: "default",
    max_rows: 1000,
    max_rows_source: "default",
  } as const;

  it("shows them on an application database", () => {
    renderViewer(connection({ kind: "appdb", name: "orders", ...limits }));
    expect(screen.getByRole("heading", { name: "Statement limits" })).toBeInTheDocument();
  });

  it("has none on another kind", () => {
    renderViewer(connection());
    expect(screen.queryByRole("heading", { name: "Statement limits" })).not.toBeInTheDocument();
  });
});

// Only an api connection sends what its callers write (#3183).
describe("ConnectionViewer call arguments", () => {
  it("shows whether they are kept, on an api connection the file declares too", () => {
    const call_arguments = { kept: false, changes: [] };
    renderViewer(connection({ kind: "api", name: "translate", file_declared: true, call_arguments }));
    expect(screen.getByTestId("call-arguments")).toHaveTextContent("Not kept");
  });

  it("has none on another kind", () => {
    renderViewer(connection());
    expect(screen.queryByTestId("call-arguments")).not.toBeInTheDocument();
  });
});

describe("ConnectionViewer edit and delete affordances", () => {
  // The API refuses both writes for a connection the configuration file
  // declares: a delete takes it out of every live toolkit until each replica
  // restarts, and a save reaches the running process but is discarded at the
  // next restart. The page has to say so rather than offer buttons that 409.
  it("withholds edit and delete and names the file for a file-declared connection", () => {
    renderViewer(connection({ file_declared: true }));

    expect(
      screen.queryByLabelText("Delete Trino/acme-warehouse"),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Edit" })).not.toBeInTheDocument();
    expect(
      screen.getByText(/declared in the platform configuration file/i),
    ).toBeInTheDocument();
  });

  // source is "both" for a file-declared connection too, because the backfill
  // seeds it a stored row. Keying the affordance on source would withhold
  // delete from every admin-created connection its toolkit serves.
  it("offers edit and delete for a stored connection with the same source", () => {
    renderViewer(connection({ source: "both" }));

    expect(
      screen.getByLabelText("Delete Trino/acme-warehouse"),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit" })).toBeInTheDocument();
    expect(
      screen.queryByText(/declared in the platform configuration file/i),
    ).not.toBeInTheDocument();
    // The note this replaced claimed a config-file entry for exactly this
    // connection, which an admin-created one does not have.
    expect(
      screen.queryByText(/also exists in the config file/i),
    ).not.toBeInTheDocument();
  });

  it("offers edit and delete for a database-only connection", () => {
    renderViewer(connection({ source: "database" }));

    expect(
      screen.getByLabelText("Delete Trino/acme-warehouse"),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit" })).toBeInTheDocument();
  });
});

// A connection can carry both OAuth config vocabularies. The canonical keys
// win, so the legacy ones hold values nothing reads. Listing both sets as
// equals is how a real client id sat beside a placeholder with nothing saying
// which one the connection was live on (#1682).
describe("ConnectionViewer — a connection carrying both OAuth vocabularies", () => {
  const mixed = connection({
    kind: "api",
    name: "analytics",
    connection: "analytics",
    config: {
      base_url: "https://analytics.example.com",
      auth_mode: "oauth",
      oauth_grant: "authorization_code",
      oauth_client_id: "PENDING-REPLACE-ME",
      oauth2_client_id: "986495125425.apps.googleusercontent.com",
    },
  });

  it("marks the shadowed key and says which vocabulary is in use", () => {
    renderViewer(mixed);

    expect(screen.getByText("shadowed")).toBeInTheDocument();
    expect(
      screen.getByText(/both OAuth configuration vocabularies/i),
    ).toBeInTheDocument();
    expect(
      screen.getByText("986495125425.apps.googleusercontent.com"),
    ).toHaveClass("line-through");
    expect(screen.getByText("PENDING-REPLACE-ME")).not.toHaveClass(
      "line-through",
    );
  });

  it("marks nothing on a single-vocabulary connection", () => {
    renderViewer(
      connection({
        kind: "api",
        config: {
          auth_mode: "oauth",
          oauth_grant: "client_credentials",
          oauth_client_id: "platform-client",
        },
      }),
    );

    expect(screen.queryByText("shadowed")).not.toBeInTheDocument();
    expect(
      screen.queryByText(/both OAuth configuration vocabularies/i),
    ).not.toBeInTheDocument();
  });
});

// An api connection with no catalog works, and nothing can discover what it
// does (#2271): the viewer says so and offers both fixes.
describe("ConnectionViewer for an api connection with no catalog", () => {
  it("says discovery is off and offers to link or create a catalog", async () => {
    const onEdit = vi.fn();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <ConnectionViewer
          connection={connection({ kind: "api", name: "acme-erp", config: { base_url: "https://erp.example.com" } })}
          isReadOnly={false}
          onEdit={onEdit}
          onDeleted={vi.fn()}
          onNavigate={vi.fn()}
        />
      </QueryClientProvider>,
    );
    expect(screen.getByText("No catalog: discovery is off")).toBeInTheDocument();
    screen.getByRole("button", { name: "Link a catalog" }).click();
    expect(onEdit).toHaveBeenCalledOnce();
    expect(screen.getByRole("link", { name: "Create a catalog" })).toHaveAttribute("href", "/portal/admin/api-catalogs");
  });

  it("says nothing for an api connection with a catalog", () => {
    renderViewer(connection({ kind: "api", name: "acme-crm", config: { catalog_id: "crm" } }));
    expect(screen.queryByText("No catalog: discovery is off")).not.toBeInTheDocument();
  });

  it("offers only the create link on a file-declared connection", () => {
    renderViewer(connection({ kind: "api", name: "acme-erp", config: {}, file_declared: true }));
    expect(screen.getByText("No catalog: discovery is off")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Link a catalog" })).not.toBeInTheDocument();
  });
});

describe("ConnectionViewer kind label", () => {
  // An application database is an application's own store, not a data
  // source; the badge says what it is rather than its kind identifier (#2428).
  it("names an appdb connection AppDB", () => {
    renderViewer(connection({ kind: "appdb", name: "orders", connection: "orders", tools: [] }));
    expect(screen.getAllByText("AppDB").length).toBeGreaterThan(0);
  });

  it("names every other kind the same way", () => {
    renderViewer(connection());
    expect(screen.queryByText("AppDB")).not.toBeInTheDocument();
    expect(screen.getAllByText("Trino").length).toBeGreaterThan(0);
    expect(screen.queryByText("trino")).not.toBeInTheDocument();
  });
});

// #3016: an authorization_code connection may be saved before its client is
// registered; the empty fields read "Not set", a stored-secret reference
// reads as written.
describe("ConnectionViewer — a client not registered yet", () => {
  it("shows an empty client id as Not set and a reference as written", () => {
    renderViewer(
      connection({
        kind: "api",
        name: "acme-crm",
        config: {
          catalog_id: "crm",
          auth_mode: "oauth",
          oauth_grant: "authorization_code",
          oauth_client_id: "",
          oauth_client_secret: "{{secret:crm-client-secret}}",
        },
      }),
    );
    expect(screen.getByText("Not set")).toBeInTheDocument();
    expect(screen.getByText("{{secret:crm-client-secret}}")).toBeInTheDocument();
  });
});

describe("ConnectionViewer for a connection waiting for a secret's value (#3199)", () => {
  const shipping = { kind: "api", name: "acme-shipping", config: { credential: "{{secret:acme-shipping-key}}" } };

  it("names the secret and opens where its value is entered", () => {
    const nav = vi.fn();
    renderViewer(connection({ ...shipping, waiting_for: ["acme-shipping-key"] }), nav);
    expect(screen.getByText("Waiting for a value")).toBeInTheDocument();
    const notice = screen.getByRole("region", { name: "Waiting for a value" });
    expect(notice).toHaveTextContent(
      "Waiting for acme-shipping-keyThis connection sends a secret that has no value yet. Calls are refused until an administrator enters it. Enter the value",
    );
    for (const name of ["acme-shipping-key", "Enter the value"]) {
      fireEvent.click(within(notice).getByRole("button", { name }));
    }
    expect(nav.mock.calls).toEqual([["/admin/secrets/acme-shipping-key"], ["/admin/secrets/acme-shipping-key"]]);
  });

  it("names each of several", () => {
    renderViewer(connection({ ...shipping, waiting_for: ["a-key", "b-key", "c-key"] }));
    const notice = screen.getByRole("region", { name: "Waiting for a value" });
    expect(notice).toHaveTextContent("Waiting for a-key, b-key and c-keyThis connection sends secrets that have no value yet.");
    expect(within(notice).queryByRole("button", { name: "Enter the value" })).toBeNull();
  });

  it("shows nothing of it once the value was entered", () => {
    renderViewer(connection({ ...shipping, waiting_for: [] }));
    expect(screen.queryByText("Waiting for a value")).toBeNull();
    expect(screen.queryByRole("region", { name: "Waiting for a value" })).toBeNull();
  });
});
