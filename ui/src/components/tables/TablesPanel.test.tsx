import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { render, screen, cleanup, waitFor, fireEvent, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { TablesPanel } from "./TablesPanel";
import type { TableConnectionList, TableRegistrationList } from "@/api/tables/types";

// What is asserted here is the panel's four states: a file nothing can hold a
// table for, a file with none registered, one registered against the current
// version, and one left behind by a newer version. The last is the state a
// reader cannot discover from the rows themselves, which is why it is on the
// page at all.

const CONNECTIONS: TableConnectionList = {
  connections: [{ name: "scratch", catalog: "scratch", schema: "uploads" }],
};

const REGISTERED: TableRegistrationList = {
  table_registrations: [
    {
      id: "reg_1",
      source_kind: "asset",
      source_id: "ast-1",
      connection: "scratch",
      catalog: "scratch",
      schema: "uploads",
      table: "analyst_vendor_keys",
      location: "s3://portal-assets/artifacts/u1/ast-1/",
      columns: [
        { name: "store_id", type: "VARCHAR" },
        { name: "rebate_pct", type: "VARCHAR" },
      ],
      registered_by: "alice@example.com",
      registered_at: "2026-08-20T14:12:00Z",
      query_table: "scratch.uploads.analyst_vendor_keys",
      stale: false,
      repair: false,
      follow: true,
    },
  ],
};

// stubRegister answers the panel's two reads and the register write, so a test
// can drive the form to a refusal and back out of it.
function stubRegister(register: () => Response) {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes("/table-connections")) {
        return Promise.resolve(new Response(JSON.stringify(CONNECTIONS), { status: 200 }));
      }
      if (url.includes("/tables") && (init?.method ?? "GET") === "POST") {
        return Promise.resolve(register());
      }
      if (url.includes("/tables")) {
        return Promise.resolve(new Response(JSON.stringify({ table_registrations: [] }), { status: 200 }));
      }
      return Promise.reject(new Error(`unexpected request: ${url}`));
    }),
  );
}

// stubFetch answers the panel's two reads. Each test declares what the two
// routes return; anything else is a failure rather than a silent empty body.
function stubFetch(connections: unknown, registrations: unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/table-connections")) {
        return Promise.resolve(new Response(JSON.stringify(connections), { status: 200 }));
      }
      if (url.includes("/tables")) {
        return Promise.resolve(new Response(JSON.stringify(registrations), { status: 200 }));
      }
      return Promise.reject(new Error(`unexpected request: ${url}`));
    }),
  );
}

function renderPanel(props: Partial<Parameters<typeof TablesPanel>[0]> = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <TablesPanel
        kind="asset"
        id="ast-1"
        contentType="text/csv"
        filename="vendor-keys.csv"
        canModify
        {...props}
      />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  stubFetch(CONNECTIONS, { table_registrations: [] });
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("registering a stored file as a table", () => {
  it("is absent for a file that cannot be a table", async () => {
    renderPanel({ contentType: "text/html" });
    // Nothing renders and nothing is fetched: an HTML asset has no header row
    // to take columns from, so the action was never on offer.
    await waitFor(() => {
      expect(screen.queryByText("Query as a table")).not.toBeInTheDocument();
    });
  });

  it("shows a webhook window's table as the source's, with nothing to drop (#1870)", async () => {
    const hour = REGISTERED.table_registrations[0]!;
    stubFetch(CONNECTIONS, {
      table_registrations: [
        {
          ...hour,
          id: "reg_wh",
          source_kind: "webhook",
          source_id: "email-events",
          query_table: "scratch_resources.uploads.webhook_email_events",
          format: "parquet",
          follow: false,
        },
      ],
    });
    renderPanel({ kind: "resource", id: "res-hour", contentType: "application/vnd.apache.parquet", filename: "03-00.parquet" });
    expect(await screen.findByText("Part of webhook source email-events")).toBeInTheDocument();
    expect(screen.queryByLabelText(/Drop scratch_resources/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Pinned/)).not.toBeInTheDocument();
  });

  it("is offered on a JSON-lines file, which a table reads exactly", async () => {
    renderPanel({ contentType: "application/x-ndjson", filename: "tickets.jsonl" });
    expect(await screen.findByText("Query as a table")).toBeInTheDocument();
  });

  it("is absent when no connection can hold a table", async () => {
    stubFetch({ connections: [] }, { table_registrations: [] });
    renderPanel();
    await waitFor(() => {
      expect(screen.queryByText("Query as a table")).not.toBeInTheDocument();
    });
  });

  it("says so when the file is registered nowhere", async () => {
    renderPanel();
    expect(await screen.findByText("Query as a table")).toBeInTheDocument();
    expect(await screen.findByText(/not registered as a table yet/i)).toBeInTheDocument();
  });

  it("names the table, its connection, and its columns", async () => {
    stubFetch(CONNECTIONS, REGISTERED);
    renderPanel();

    expect(await screen.findByText("scratch.uploads.analyst_vendor_keys")).toBeInTheDocument();
    expect(screen.getByText("store_id")).toBeInTheDocument();
    expect(screen.getByText("rebate_pct")).toBeInTheDocument();
    // No stale warning on a table that points at the current version.
    expect(screen.queryByText(/newer version than the table points at/i)).not.toBeInTheDocument();
  });

  it("warns when the file has moved on since the table was registered", async () => {
    stubFetch(CONNECTIONS, {
      table_registrations: [{ ...REGISTERED.table_registrations[0], stale: true, follow: false }],
    });
    renderPanel();

    expect(await screen.findByText(/newer version than the table points at/i)).toBeInTheDocument();
    expect(screen.getByText("Pinned to its version")).toBeInTheDocument();
  });

  // A table follows its file unless it was pinned (#1536), and the panel says
  // which rule each table is under, because the next version of the file will
  // reach one and not the other.
  it("says a table follows the file, and why one that follows is still behind", async () => {
    stubFetch(CONNECTIONS, REGISTERED);
    renderPanel();
    expect(await screen.findByText("Follows the file")).toBeInTheDocument();

    cleanup();
    stubFetch(CONNECTIONS, {
      table_registrations: [
        {
          ...REGISTERED.table_registrations[0],
          stale: true,
          follow: true,
          follow_error: "the coordinator refused the statement.",
        },
      ],
    });
    renderPanel();
    expect(
      await screen.findByText(/could not be moved onto its current version: the coordinator refused/i),
    ).toBeInTheDocument();
    expect(screen.queryByText(/newer version than the table points at/i)).not.toBeInTheDocument();
  });

  it("says which tables correct the file, and only where that does something", async () => {
    // A table that corrects its file writes versions of it nobody typed
    // (#1577), so a reader of the file's history is told which table does it.
    stubFetch(CONNECTIONS, {
      table_registrations: [{ ...REGISTERED.table_registrations[0], follow: true, repair: true }],
    });
    renderPanel();
    expect(await screen.findByText("Corrects the file")).toBeInTheDocument();

    // A pinned table is never moved onto a new version, so it never meets one
    // to correct: saying it corrects the file would promise nothing.
    cleanup();
    stubFetch(CONNECTIONS, {
      table_registrations: [{ ...REGISTERED.table_registrations[0], follow: false, repair: true }],
    });
    renderPanel();
    expect(await screen.findByText("Pinned to its version")).toBeInTheDocument();
    expect(screen.queryByText("Corrects the file")).not.toBeInTheDocument();
  });

  it("registers a following table unless the person turns it off", async () => {
    const bodies: string[] = [];
    stubRegister(() => {
      return new Response(JSON.stringify(REGISTERED.table_registrations[0]), { status: 201 });
    });
    const fetchMock = vi.mocked(fetch);
    fetchMock.mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes("/table-connections")) {
        return Promise.resolve(new Response(JSON.stringify(CONNECTIONS), { status: 200 }));
      }
      if (url.includes("/tables") && init?.method === "POST") {
        bodies.push(String(init.body));
        return Promise.resolve(new Response(JSON.stringify(REGISTERED.table_registrations[0]), { status: 201 }));
      }
      return Promise.resolve(new Response(JSON.stringify({ table_registrations: [] }), { status: 200 }));
    });
    renderPanel();
    fireEvent.click(await screen.findByRole("button", { name: /register/i }));

    const follow = await screen.findByTestId("table-follow");
    expect((follow as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Register" }));
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(JSON.parse(bodies[0]!)).not.toHaveProperty("follow");

    fireEvent.click(await screen.findByRole("button", { name: /register/i }));
    fireEvent.click(await screen.findByTestId("table-follow"));
    fireEvent.click(screen.getByRole("button", { name: "Register" }));
    await waitFor(() => expect(bodies).toHaveLength(2));
    expect(JSON.parse(bodies[1]!).follow).toBe(false);
  });

  // Registering is authority over the file, not access to it, so the routes
  // behind this panel answer a reader as if the file had no tables. Showing
  // them the panel would say "not registered as a table yet" about a file that
  // may well be, so the panel is absent for them entirely.
  it("is absent for a reader who cannot modify the file", async () => {
    const requested: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        requested.push(String(input));
        return Promise.resolve(new Response(JSON.stringify(REGISTERED), { status: 200 }));
      }),
    );
    renderPanel({ canModify: false });

    await waitFor(() => {
      expect(screen.queryByText("Query as a table")).not.toBeInTheDocument();
    });
    expect(requested).toHaveLength(0);
  });

  it("opens a form naming where the table will be created", async () => {
    renderPanel();
    fireEvent.click(await screen.findByRole("button", { name: /register/i }));

    expect(await screen.findByLabelText(/connection/i)).toBeInTheDocument();
    expect(screen.getByText(/scratch\.uploads/)).toBeInTheDocument();
    // The placeholder shows what leaving the name empty produces, rather than
    // an unrelated example.
    expect(screen.getByPlaceholderText("vendor_keys")).toBeInTheDocument();
  });
});

// A CSV whose cells carry line breaks cannot be read by a query engine the way
// it is stored: every such row is torn into fragments and the fields after the
// tear land in the wrong columns, with nothing anywhere reporting a problem
// (#1441). The registration is refused instead, and what the panel owes the
// person is the way out of it -- a control, not an instruction to go and fix
// the file themselves.
describe("a CSV a query engine cannot read", () => {
  const NEEDS_REPAIR = {
    type: "urn:mcp-data-platform:problem:csv-needs-repair",
    title: "Conflict",
    status: 409,
    detail:
      "153 rows in this file have a line break inside a cell (in address), and a table reads a " +
      "line break as the end of the row, so each of those rows would be torn into fragments.",
  };

  async function openFormAndRegister() {
    renderPanel();
    fireEvent.click(await screen.findByRole("button", { name: /^register$/i }));
    fireEvent.click(await screen.findByRole("button", { name: /^register$/i }));
  }

  it("reads the refusal in a dialog rather than wrapped into the column", async () => {
    stubRegister(
      () =>
        new Response(JSON.stringify(NEEDS_REPAIR), {
          status: 409,
          headers: { "Content-Type": "application/problem+json" },
        }),
    );
    await openFormAndRegister();

    // The details column is 320px and a CSV refusal is several sentences, so
    // it is read in a dialog instead (#1780). #1617 had to make the repair
    // control wrap like a paragraph to fit that column; in a dialog it is an
    // ordinary button again.
    const panel = await screen.findByTestId("modal-panel");
    expect(panel).toBeTruthy();
    const repair = await screen.findByTestId("table-repair-button");
    expect(panel.contains(repair)).toBe(true);
    expect(repair.className).not.toContain("whitespace-normal");
    expect(repair.className).not.toContain("h-auto");

    // And the reason is inside the same dialog, at a readable measure.
    const reason = screen.getByTestId("table-register-error");
    expect(panel.contains(reason)).toBe(true);
  });

  it("closes the refusal without registering anything", async () => {
    stubRegister(
      () =>
        new Response(JSON.stringify(NEEDS_REPAIR), {
          status: 409,
          headers: { "Content-Type": "application/problem+json" },
        }),
    );
    await openFormAndRegister();
    const panel = await screen.findByTestId("modal-panel");

    // The form behind it has its own Cancel, so the dialog's is found inside
    // the dialog rather than by name across the page.
    fireEvent.click(within(panel).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByTestId("modal-panel")).toBeNull());
  });

  it("offers only a dismiss for a refusal with no next step", async () => {
    stubRegister(
      () =>
        new Response(JSON.stringify({ detail: "that name is already registered" }), {
          status: 409,
          headers: { "Content-Type": "application/problem+json" },
        }),
    );
    await openFormAndRegister();

    await screen.findByTestId("modal-panel");
    expect(screen.getByTestId("table-register-error").textContent).toContain(
      "that name is already registered",
    );
    expect(screen.queryByTestId("table-repair-button")).toBeNull();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
  });

  it("offers to correct the file rather than handing the problem back", async () => {
    stubRegister(
      () =>
        new Response(JSON.stringify(NEEDS_REPAIR), {
          status: 409,
          headers: { "Content-Type": "application/problem+json" },
        }),
    );
    await openFormAndRegister();

    expect(await screen.findByText(/line break inside a cell/i)).toBeInTheDocument();
    expect(await screen.findByTestId("table-repair-button")).toBeInTheDocument();
    // The uploaded file is kept, so the correction can be undone.
    expect(screen.getByText(/version before it/i)).toBeInTheDocument();
    // Following is on, so the correction is a standing one (#1577).
    expect(screen.getByText(/The table keeps correcting/)).toBeInTheDocument();
  });

  it("does not promise to keep correcting a table the person has pinned", async () => {
    // repair is a standing choice only for a table that follows its file: a
    // pinned one is never moved onto a new version, so it never meets one to
    // correct (#1577). The offer has to say which of the two this will be,
    // because the Follow the file box above it is the person's to untick.
    stubRegister(
      () =>
        new Response(JSON.stringify(NEEDS_REPAIR), {
          status: 409,
          headers: { "Content-Type": "application/problem+json" },
        }),
    );
    renderPanel();
    fireEvent.click(await screen.findByRole("button", { name: /^register$/i }));
    fireEvent.click(await screen.findByTestId("table-follow"));
    fireEvent.click(await screen.findByRole("button", { name: /^register$/i }));

    expect(await screen.findByTestId("table-repair-button")).toBeInTheDocument();
    expect(screen.getByText(/This corrects the file once/)).toBeInTheDocument();
    expect(screen.queryByText(/The table keeps correcting/)).not.toBeInTheDocument();
  });

  it("says what the correction changed once it is made", async () => {
    let repairAsked = false;
    stubRegister(() => {
      if (!repairAsked) {
        repairAsked = true;
        return new Response(JSON.stringify(NEEDS_REPAIR), { status: 409 });
      }
      return new Response(
        JSON.stringify({
          ...REGISTERED.table_registrations[0],
          repaired: "Saved version 2 of this file, which put 153 rows back onto one line.",
        }),
        { status: 201 },
      );
    });
    await openFormAndRegister();

    fireEvent.click(await screen.findByTestId("table-repair-button"));
    expect(await screen.findByTestId("table-repair-notice")).toHaveTextContent(
      /Saved version 2 of this file/,
    );
  });

  // Every other refusal -- a name someone else holds, a connection this person
  // cannot reach -- is a refusal the platform cannot correct, so the control is
  // absent rather than offering something that would not help.
  it("offers nothing on a refusal it cannot correct", async () => {
    stubRegister(
      () =>
        new Response(
          JSON.stringify({
            type: "about:blank",
            status: 409,
            detail: "scratch.uploads.analyst_vendor_keys is already registered by bob@example.com",
          }),
          { status: 409 },
        ),
    );
    await openFormAndRegister();

    expect(await screen.findByText(/already registered by bob@example.com/)).toBeInTheDocument();
    expect(screen.queryByTestId("table-repair-button")).not.toBeInTheDocument();
  });
});

// #3146 and #3147: how a CSV's first line is read, the warning a first line
// that looks like data earns, and a table read from a Parquet copy.
describe("a CSV's header and a converted copy", () => {
  function captureBodies(answer: object): string[] {
    const bodies: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        if (url.includes("/table-connections")) {
          return Promise.resolve(new Response(JSON.stringify(CONNECTIONS), { status: 200 }));
        }
        if (url.includes("/tables") && init?.method === "POST") {
          bodies.push(String(init.body));
          return Promise.resolve(new Response(JSON.stringify(answer), { status: 201 }));
        }
        return Promise.resolve(new Response(JSON.stringify({ table_registrations: [] }), { status: 200 }));
      }),
    );
    return bodies;
  }

  it("reads the first line as a header unless the person turns it off, and sends the names given", async () => {
    const bodies = captureBodies(REGISTERED.table_registrations[0]!);
    renderPanel();
    fireEvent.click(await screen.findByRole("button", { name: /register/i }));

    const header = await screen.findByTestId("table-header");
    expect((header as HTMLInputElement).checked).toBe(true);
    expect(screen.queryByLabelText(/column names/i)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Register" }));
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(JSON.parse(bodies[0]!)).not.toHaveProperty("header");
    expect(JSON.parse(bodies[0]!)).not.toHaveProperty("columns");

    fireEvent.click(await screen.findByRole("button", { name: /register/i }));
    fireEvent.click(await screen.findByTestId("table-header"));
    expect(screen.getByText(/Left\s+empty: col1, col2, col3\./)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(/column names/i), {
      target: { value: "zip varchar, amount decimal(10,2), state" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Register" }));
    await waitFor(() => expect(bodies).toHaveLength(2));
    const sent = JSON.parse(bodies[1]!);
    expect(sent.header).toBe(false);
    expect(sent.columns).toEqual(["zip varchar", "amount decimal(10,2)", "state"]);

    fireEvent.click(await screen.findByRole("button", { name: /register/i }));
    fireEvent.click(await screen.findByTestId("table-header"));
    fireEvent.click(screen.getByRole("button", { name: "Register" }));
    await waitFor(() => expect(bodies).toHaveLength(3));
    expect(JSON.parse(bodies[2]!)).not.toHaveProperty("columns");
  });

  it("warns, beside the new table, when the first line looks like data", async () => {
    captureBodies({ ...REGISTERED.table_registrations[0]!, warnings: ["The first line looks like data"] });
    renderPanel();
    fireEvent.click(await screen.findByRole("button", { name: /register/i }));
    fireEvent.click(await screen.findByRole("button", { name: "Register" }));
    const warning = await screen.findByTestId("table-header-warning");
    expect(within(warning).getByText("The first line looks like data")).toBeInTheDocument();
    expect(warning).toHaveTextContent("First line is a header turned off");
  });

  it("says a table reads a Parquet copy of the file", async () => {
    stubFetch(CONNECTIONS, {
      table_registrations: [{ ...REGISTERED.table_registrations[0]!, format: "parquet", converted: true }],
    });
    renderPanel();
    expect(await screen.findByTestId("table-converted")).toHaveTextContent(
      "Read from a Parquet copy, rebuilt with each new version of the file.",
    );
  });
});
