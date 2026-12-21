import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { getResponse } from "msw";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { mockSecrets, mockShippingConnections, mockWaitingSecret } from "@/mocks/data/secrets";
import { projectHandlers } from "@/mocks/handlers/projects";
import { projectSecretHandlers } from "@/mocks/handlers/projectSecrets";

const h = vi.hoisted(() => ({
  list: { data: undefined as unknown, isLoading: false, isError: false },
  one: { data: undefined as unknown, isLoading: false, error: null as unknown },
  put: vi.fn(),
  putError: null as unknown,
  remove: vi.fn(),
  codeAsked: false,
  effective: { data: undefined as unknown, isLoading: false, isError: false },
}));

vi.mock("@/api/admin/hooks", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/admin/hooks")>();
  return {
    ...actual,
    useSecrets: () => h.list,
    useSecret: () => h.one,
    useEffectiveConnections: () => h.effective,
    useSecretCode: (_name: string, enabled: boolean) => {
      h.codeAsked = enabled;
      return {
        data: enabled ? { code: "482913", seconds_left: 17, totp: { algorithm: "SHA1", digits: 6, period: 30 } } : undefined,
        isFetching: false,
        error: null,
        refetch: vi.fn(),
      };
    },
    usePutSecret: () => ({
      mutate: h.put,
      isPending: false,
      error: h.putError,
    }),
    useDeleteSecret: () => ({
      mutateAsync: h.remove,
      isPending: false,
      error: null,
    }),
    usePersonas: () => ({
      data: { personas: [{ name: "admin" }, { name: "finance" }] },
      isLoading: false,
    }),
    useConnections: () => ({
      data: {
        connections: [
          { kind: "api", name: "selenium-grid" },
          { kind: "graphql", name: "tableau-meta" },
          { kind: "mcp", name: "vendor-mcp" },
          { kind: "trino", name: "warehouse" },
          { kind: "appdb", name: "orders" },
        ],
      },
      isLoading: false,
    }),
  };
});

vi.mock("@/components/LoadingIndicator", () => ({
  LoadingIndicator: () => <div>Loading</div>,
}));

import { AdminSecretRoutes } from "./AdminSecretRoutes";

const nav = vi.fn();
const back = vi.fn();
const at = (route: string) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AdminSecretRoutes route={route} onNavigate={nav} onBack={back} />
    </QueryClientProvider>,
  );

/** addConnection allows the secret for a connection, picked by name from Add. */
const addConnection = (name: string) => {
  fireEvent.pointerDown(screen.getByRole("button", { name: "Add a connection" }), { button: 0, ctrlKey: false });
  fireEvent.change(screen.getByLabelText("Find a connection"), { target: { value: name } });
  fireEvent.click(screen.getByRole("option"));
};

beforeEach(() => {
  cleanup();
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const res = await getResponse([...projectSecretHandlers, ...projectHandlers], new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  h.list = { data: { secrets: mockSecrets }, isLoading: false, isError: false };
  h.one = { data: mockSecrets[0], isLoading: false, error: null };
  h.put.mockReset();
  h.remove.mockReset();
  h.putError = null;
  h.effective = { data: mockShippingConnections(["acme-shipping-key"]), isLoading: false, isError: false };
  nav.mockReset();
  back.mockReset();
});

describe("Secrets list", () => {
  it("lists each secret with its placeholder and scope, and opens one on row click", () => {
    at("/admin/secrets");
    expect(screen.getByText("{{secret:portal_password}}")).toBeTruthy();
    expect(screen.getAllByText("Any").length).toBeGreaterThan(0);
    // An authenticator seed is named by its code's placeholder (#2065).
    expect(screen.getByText("{{totp:portal_mfa}}")).toBeTruthy();
    expect(screen.getByText("finance")).toBeTruthy();
    fireEvent.click(screen.getByText("billing_api_key"));
    expect(nav).toHaveBeenCalledWith("/admin/secrets/billing_api_key");
    fireEvent.click(screen.getByRole("button", { name: /New secret/ }));
    expect(nav).toHaveBeenCalledWith("/admin/secrets/new");
  });

  it("wraps a long description, name and connection list inside their columns (#2070)", () => {
    at("/admin/secrets");
    // TableCell sets whitespace-nowrap on every cell; a cell that holds free
    // text must override it, or the text runs past its max-w under the next
    // column. jsdom draws nothing, so the class is what can be asserted.
    const wraps = (el: HTMLElement | null) => {
      const cell = el?.closest("td");
      expect(cell).toBeTruthy();
      expect(cell!.className).toContain("whitespace-normal");
      expect(cell!.className).not.toContain("whitespace-nowrap");
    };
    wraps(screen.getByText(/reports-reader@acme-reporting/));
    wraps(screen.getByText("reporting_service_account"));
    wraps(screen.getByText("google-drive-exports"));
    wraps(screen.getByText("reporting-analyst"));
  });

  it("narrows the table by name, description, connection and persona, and clears (#2352)", () => {
    window.history.replaceState(null, "", "/portal/admin/secrets");
    at("/admin/secrets");
    const search = screen.getByRole("textbox", { name: "Search secrets" });
    const rows = () => screen.getAllByRole("row").slice(1).map((r) => r.textContent ?? "");

    fireEvent.change(search, { target: { value: "PORTAL_" } });
    expect(rows()).toHaveLength(2);
    expect(rows().join()).toContain("portal_password");
    expect(rows().join()).toContain("portal_mfa");

    fireEvent.change(search, { target: { value: "export call" } });
    expect(rows()).toHaveLength(1);
    expect(rows()[0]).toContain("billing_api_key");

    fireEvent.change(search, { target: { value: "google-drive" } });
    expect(rows()).toHaveLength(1);
    expect(rows()[0]).toContain("reporting_service_account");

    // A persona name finds the secrets that list it and the ones no persona
    // list restricts, since those are allowed for every persona.
    fireEvent.change(search, { target: { value: "finance" } });
    expect(rows().map((r) => r.split("{{")[0])).toEqual(["portal_password", "billing_api_key", "portal_mfa"]);

    fireEvent.change(search, { target: { value: "nothing-like-this" } });
    expect(screen.getByText("No secrets match.")).toBeTruthy();

    fireEvent.change(search, { target: { value: "" } });
    expect(rows()).toHaveLength(4);
  });

  it("keeps the search in the address, and reads it back on a reload (#2352)", () => {
    window.history.replaceState(null, "", "/portal/admin/secrets");
    at("/admin/secrets");
    fireEvent.change(screen.getByRole("textbox", { name: "Search secrets" }), {
      target: { value: "billing api" },
    });
    expect(window.location.search).toBe("?q=billing+api");

    cleanup();
    at("/admin/secrets");
    expect((screen.getByRole("textbox", { name: "Search secrets" }) as HTMLInputElement).value).toBe("billing api");
    expect(screen.getAllByRole("row")).toHaveLength(2);
    window.history.replaceState(null, "", "/portal/admin/secrets");
  });

  it("says when there is none, and when the list cannot be read", () => {
    h.list = { data: { secrets: [] }, isLoading: false, isError: false };
    at("/admin/secrets");
    expect(screen.getByText("No secret yet.")).toBeTruthy();
    cleanup();
    h.list = { data: undefined, isLoading: false, isError: true };
    at("/admin/secrets");
    expect(screen.getByText("The secrets could not be read.")).toBeTruthy();
  });
});

describe("Secret editor", () => {
  it("creates a secret with its value and scope", () => {
    at("/admin/secrets/new");
    fireEvent.click(screen.getByRole("button", { name: "Create secret" }));
    expect(screen.getByText("A new secret needs a value.")).toBeTruthy();
    expect(h.put).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText(/^Name/), {
      target: { value: "portal_pw" },
    });
    fireEvent.change(screen.getByLabelText(/^Value/), {
      target: { value: "hunter22" },
    });
    // A graphql or mcp connection's configuration may name a secret too
    // (#2066), and so may a trino password (#1806) and an application
    // database's (#2403).
    fireEvent.pointerDown(screen.getByRole("button", { name: "Add a connection" }), { button: 0, ctrlKey: false });
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual([
      "orders", "selenium-grid", "tableau-meta", "vendor-mcp", "warehouse",
    ]);
    fireEvent.click(screen.getByRole("option", { name: "selenium-grid" }));
    fireEvent.click(screen.getByLabelText("finance"));
    fireEvent.click(screen.getByRole("button", { name: "Create secret" }));
    expect(h.put).toHaveBeenCalledWith(
      {
        name: "portal_pw",
        body: {
          description: "",
          kind: "value",
          value: "hunter22",
          allow_connections: ["selenium-grid"],
          allow_personas: ["finance"],
        },
      },
      expect.anything(),
    );
  });

  // #2388: a reserved use the platform reads (a bot check's provider key) is
  // offered as a Platform use rather than a connection; choosing bot_check
  // clears and disables the personas, which such a secret names none of.
  it("offers platform uses, and a bot check secret names no personas", () => {
    at("/admin/secrets/new");
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "forms_turnstile" } });
    fireEvent.change(screen.getByLabelText(/^Value/), { target: { value: "0x4AAA-secret" } });
    fireEvent.click(screen.getByLabelText("finance"));
    fireEvent.click(screen.getByLabelText(/^bot_check/));
    expect(screen.getByRole("group", { name: "Personas" })).toBeDisabled();
    expect((screen.getByLabelText("finance") as HTMLInputElement).checked).toBe(false);
    expect(screen.getByLabelText(/^script_token/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Create secret" }));
    expect(h.put).toHaveBeenCalledWith(
      {
        name: "forms_turnstile",
        body: {
          description: "",
          kind: "value",
          value: "0x4AAA-secret",
          allow_connections: ["bot_check"],
          allow_personas: [],
        },
      },
      expect.anything(),
    );
  });

  it("keeps a stored secret's platform use apart from its connections when it is changed", () => {
    h.one = {
      data: { ...mockSecrets[0], allow_connections: ["bot_check", "selenium-grid"], allow_personas: [] },
      isLoading: false,
      error: null,
    };
    at("/admin/secrets/" + (mockSecrets[0] as { name: string }).name);
    const connections = screen.getByRole("group", { name: "Connections" });
    expect(connections.textContent).not.toContain("bot_check");
    expect((screen.getByLabelText(/^bot_check/) as HTMLInputElement).checked).toBe(true);
    addConnection("warehouse");
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    expect(h.put).toHaveBeenCalledWith(
      expect.objectContaining({
        body: expect.objectContaining({ allow_connections: ["bot_check", "selenium-grid", "warehouse"] }),
      }),
      expect.anything(),
    );
  });

  // #2065: the seed is typed where the value would be, the kind is sent, and
  // a stored seed shows its parameters and, on request, its current code.
  it("creates an authenticator seed", () => {
    at("/admin/secrets/new");
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "vendor_mfa" } });
    fireEvent.click(screen.getByRole("combobox", { name: "Kind" }));
    fireEvent.click(screen.getByRole("option", { name: "Authenticator seed" }));
    fireEvent.change(screen.getByLabelText(/^Seed/), {
      target: { value: "otpauth://totp/V:ops?secret=GEZDGNBVGY3TQOJQ" },
    });
    addConnection("selenium-grid");
    fireEvent.click(screen.getByRole("button", { name: "Create secret" }));
    expect(h.put.mock.calls[h.put.mock.calls.length - 1]![0].body).toMatchObject({
      kind: "totp",
      value: "otpauth://totp/V:ops?secret=GEZDGNBVGY3TQOJQ",
    });
  });

  it("shows a stored seed's parameters and its current code", () => {
    h.one = { data: mockSecrets.find((m) => m.name === "portal_mfa"), isLoading: false, error: null };
    at("/admin/secrets/portal_mfa");
    expect(screen.getByText("{{totp:portal_mfa}}")).toBeTruthy();
    expect(screen.getByText("30 seconds")).toBeTruthy();
    expect(h.codeAsked).toBe(false);
    expect(screen.queryByTestId("current-code")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Current code" }));
    expect(screen.getByTestId("current-code").textContent).toContain("482913");
    expect(screen.getByTestId("current-code").textContent).toContain("17 seconds left");
  });

  it("changes a secret without resending its value", () => {
    at("/admin/secrets/portal_password");
    expect(
      screen.getByText("Leave empty to keep the stored value."),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(h.put.mock.calls[0]![0].body).not.toHaveProperty("value");
  });

  it("shows what the server refused", () => {
    h.putError = new Error(
      "invalid secret: value must be at least 6 characters",
    );
    at("/admin/secrets/portal_password");
    expect(screen.getByText(/at least 6 characters/)).toBeTruthy();
  });

  it("deletes after confirming", async () => {
    at("/admin/secrets/portal_password");
    fireEvent.click(screen.getByRole("button", { name: /Delete/ }));
    fireEvent.click(
      screen.getAllByRole("button", { name: "Delete" }).slice(-1)[0]!,
    );
    await waitFor(() =>
      expect(h.remove).toHaveBeenCalledWith("portal_password"),
    );
    await waitFor(() => expect(back).toHaveBeenCalled());
  });

  it("says when a secret cannot be read, and waits while it loads", () => {
    h.one = { data: undefined, isLoading: false, error: new Error("404") };
    at("/admin/secrets/gone");
    expect(screen.getByText("This secret could not be read.")).toBeTruthy();
    cleanup();
    h.one = { data: undefined, isLoading: true, error: null };
    const { container } = at("/admin/secrets/portal_password");
    expect(container.textContent).toBe("Loading");
  });

  it("renders nothing for a path outside the section", () => {
    const { container } = at("/admin/secrets/a/b");
    expect(container.textContent).toBe("");
  });
});

describe("the Project filter on Secrets (#3158)", () => {
  const go = (search: string) => {
    window.history.replaceState(null, "", `/portal/admin/secrets${search}`);
    at("/admin/secrets");
  };
  const cells = () =>
    within(screen.getByRole("table"))
      .getAllByRole("row")
      .slice(1)
      .map((r) => within(r).getAllByRole("cell").slice(0, 2).map((c) => c.textContent).join(" | "));

  it("lists a project's secrets with why, an application's own marked with its application", async () => {
    go("?project=prj_web");
    expect(await screen.findByRole("columnheader", { name: "Why it is in this project" })).toBeInTheDocument();
    expect(cells()).toEqual([
      expect.stringMatching(/^billing_api_key.*\| Named by BILLING_KEY in booking\/prod$/),
      "payments-keyApplication booking | Stored by application booking2 people have stored their own",
      expect.stringMatching(/^portal_mfa.*\| Linked by an administrator$/),
      expect.stringMatching(/^portal_password.*\| Client secret of the sign-in for booking\/prod$/),
    ]);
    fireEvent.click(screen.getByRole("button", { name: "payments-key" }));
    expect(nav).toHaveBeenCalledWith("/applications/booking");
    fireEvent.change(screen.getByLabelText("Search secrets"), { target: { value: "client" } });
    expect(cells()).toHaveLength(1);
    expect(window.location.search).toBe("?project=prj_web&q=client");
  });

  it("chooses a project from the filter, says how many each has, and keeps it in the address", async () => {
    go("");
    fireEvent.pointerDown(await screen.findByRole("button", { name: "Project: Any" }), { button: 0, ctrlKey: false });
    fireEvent.click(await screen.findByRole("option", { name: /Northwind website ?4/ }));
    // The menu stays open over the page, which is hidden from it until then.
    expect(await screen.findByRole("button", { name: "Project: Northwind website", hidden: true })).toBeInTheDocument();
    expect(window.location.search).toBe("?project=prj_web");
  });

  it("says when no secret belongs to the project's work", async () => {
    go("?project=prj_report");
    expect(await screen.findByText("No secret belongs to Quarterly reporting's work.")).toBeInTheDocument();
  });

  it("lists the secrets in no project", async () => {
    go("?project=none");
    h.list = { data: { secrets: [...mockSecrets, { ...mockSecrets[0]!, name: "unused" }] }, isLoading: false, isError: false };
    cleanup();
    at("/admin/secrets");
    await waitFor(() => expect(cells()).toEqual([expect.stringMatching(/^unused/)]));
  });

  it.each([
    ["linked by an administrator", "portal_mfa"],
    ["whose work uses it", "billing_api_key"],
  ])("names a secret's projects on its own page, one %s", async (_why, name) => {
    h.one = { data: mockSecrets.find((s) => s.name === name), isLoading: false, error: null };
    at(`/admin/secrets/${name}`);
    fireEvent.click(await screen.findByRole("button", { name: "Northwind website" }));
    expect(nav).toHaveBeenCalledWith("/projects/prj_web");
    expect(screen.getByRole("button", { name: "Add to project" })).toBeInTheDocument();
  });
});

describe("a secret with no value yet (#3199)", () => {
  const list = (secrets: unknown[]) => {
    h.list = { data: { secrets }, isLoading: false, isError: false };
  };
  const rows = () => screen.getAllByRole("row").slice(1).map((r) => r.textContent ?? "");
  const waiting = (over = {}) => {
    h.one = { data: { ...mockWaitingSecret, ...over }, isLoading: false, error: null };
  };

  beforeEach(() => window.history.replaceState(null, "", "/portal/admin/secrets"));

  it("is marked in the list, and Value: Waiting leaves only those", async () => {
    list([...mockSecrets, mockWaitingSecret]);
    at("/admin/secrets");
    expect(screen.getAllByText("Waiting for a value")).toHaveLength(1);
    expect(rows()).toHaveLength(5);

    fireEvent.pointerDown(screen.getByRole("button", { name: "Value: Any" }), { button: 0, ctrlKey: false });
    fireEvent.click(await screen.findByRole("menuitemradio", { name: "Waiting" }));
    expect(rows()).toEqual([expect.stringMatching(/^acme-shipping-keyWaiting for a value/)]);
    expect(screen.getByRole("button", { name: "Value: Waiting" })).toBeInTheDocument();
    expect(window.location.search).toBe("?value=waiting");

    // The address opens the same list.
    cleanup();
    at("/admin/secrets");
    expect(rows()).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "acme-shipping-key" }));
    expect(nav.mock.calls).toEqual([["/admin/secrets/acme-shipping-key"]]);
  });

  it("says when none is waiting", () => {
    window.history.replaceState(null, "", "/portal/admin/secrets?value=waiting");
    at("/admin/secrets");
    expect(screen.getByText("No secret is waiting for a value.")).toBeInTheDocument();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("is a card with its name, state and description on a phone", () => {
    vi.stubGlobal("innerWidth", 390);
    list([mockWaitingSecret]);
    at("/admin/secrets");
    expect(screen.queryByRole("table")).toBeNull();
    const card = screen.getByRole("listitem");
    expect(card).toHaveTextContent("acme-shipping-keyWaiting for a valueAPI key of the shipping account");
    fireEvent.click(within(card).getByRole("button"));
    expect(nav).toHaveBeenCalledWith("/admin/secrets/acme-shipping-key");
    fireEvent.change(screen.getByLabelText("Search secrets"), { target: { value: "nothing" } });
    expect(screen.getByText("No secrets match.")).toBeInTheDocument();
    vi.stubGlobal("innerWidth", 1024);
  });

  it("is marked among a project's secrets, and filtered there too", async () => {
    list(mockSecrets.map((s) => ({ ...s, waiting: s.name === "portal_mfa" })));
    window.history.replaceState(null, "", "/portal/admin/secrets?project=prj_web&value=waiting");
    at("/admin/secrets");
    await waitFor(() => expect(rows()).toEqual([expect.stringMatching(/^portal_mfaWaiting for a value/)]));
  });

  it("is created without its value, for a connection there is not one of yet", () => {
    at("/admin/secrets/new");
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "acme-shipping-key" } });
    fireEvent.change(screen.getByLabelText(/^Value/), { target: { value: "typed-then-left" } });
    fireEvent.click(screen.getByLabelText("Enter the value later"));
    expect(screen.queryByLabelText(/^Value/)).toBeNull();
    expect(screen.getByText("Connections can name this secret now. Calls that need it are refused until it has a value.")).toBeInTheDocument();

    fireEvent.pointerDown(screen.getByRole("button", { name: "Add a connection" }), { button: 0, ctrlKey: false });
    // A platform use is not a connection, whoever types its name.
    fireEvent.change(screen.getByLabelText("Find a connection"), { target: { value: "bot_check" } });
    expect(screen.queryByRole("option")).toBeNull();
    fireEvent.change(screen.getByLabelText("Find a connection"), { target: { value: "acme-shipping" } });
    expect(screen.getByRole("option")).toHaveTextContent("Add acme-shippingNo connection has this name yet.");
    fireEvent.click(screen.getByRole("option"));
    addConnection("warehouse");
    fireEvent.click(screen.getByRole("button", { name: "Remove warehouse" }));
    fireEvent.click(screen.getByRole("button", { name: "Create secret" }));
    expect(h.put.mock.calls[0]![0]).toEqual({
      name: "acme-shipping-key",
      body: { description: "", kind: "value", waiting: true, allow_connections: ["acme-shipping"], allow_personas: [] },
    });
  });

  it("opens on the field it waits for, with where the value will go", () => {
    waiting({ allow_connections: ["acme-shipping", "acme-shipping-test", "acme-old", "script_token"] });
    at("/admin/secrets/acme-shipping-key");
    expect(screen.getByText(/^Created by the agent of dana\.ruiz@example\.com, /)).toBeInTheDocument();
    expect(screen.getByText("Four connections and platform uses may use this value once you save it. Check them first: someone else may have chosen them.")).toBeInTheDocument();
    expect(rows()).toEqual([
      "acme-shippinghttps://api.shipping.example.comWaiting for this secret",
      "acme-shipping-testhttps://sandbox.shipping.example.comAllowed, does not use it",
      "acme-oldNo connection has this name yet",
      "script_tokenScript tokens: the key platform.mint_token signs withPlatform use",
    ]);
    fireEvent.click(screen.getByRole("button", { name: "acme-shipping" }));
    expect(nav).toHaveBeenCalledWith("/admin/connections?kind=api&name=acme-shipping");
  });

  it("sends the value with the connections the page shows", () => {
    waiting();
    at("/admin/secrets/acme-shipping-key");
    expect(screen.getByText(/^Two connections may use this value once you save it\./)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Save value" }));
    expect(screen.getByText("Enter the value.")).toBeInTheDocument();
    expect(h.put).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Remove acme-shipping-test" }));
    expect(screen.getByText(/^One connection may use this value once you save it\. Check it first/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Value"), { target: { value: "ship-9d1c77" } });
    fireEvent.click(screen.getByRole("button", { name: "Save value" }));
    expect(h.put.mock.calls[0]![0]).toEqual({
      name: "acme-shipping-key",
      body: { description: "API key of the shipping account", kind: "value", value: "ship-9d1c77", allow_connections: ["acme-shipping"], allow_personas: [] },
    });
  });

  it("changes the rest and still waits", () => {
    waiting();
    at("/admin/secrets/acme-shipping-key");
    fireEvent.change(screen.getByLabelText("Description"), { target: { value: "Shipping" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    const body = h.put.mock.calls[0]![0].body;
    expect(body).toMatchObject({ description: "Shipping" });
    expect(body).not.toHaveProperty("value");
    expect(body).not.toHaveProperty("waiting");
  });

  it("waits for an authenticator seed the same way", () => {
    waiting({ kind: "totp" });
    at("/admin/secrets/acme-shipping-key");
    expect(screen.queryByRole("button", { name: "Current code" })).toBeNull();
    expect(screen.getByText(/^Two connections may use this seed's codes/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Seed"), { target: { value: "GEZDGNBVGY3TQOJQ" } });
    fireEvent.click(screen.getByRole("button", { name: "Save seed" }));
    expect(h.put.mock.calls[0]![0].body).toMatchObject({ kind: "totp", value: "GEZDGNBVGY3TQOJQ" });
  });

  it("is not given its value before the connections are read, and says when they cannot be", () => {
    waiting();
    h.effective = { data: undefined, isLoading: true, isError: false };
    at("/admin/secrets/acme-shipping-key");
    expect(screen.getByRole("button", { name: "Save value" })).toBeDisabled();
    expect(screen.queryByText("No connection has this name yet")).toBeNull();
    cleanup();
    h.effective = { data: undefined, isLoading: false, isError: true };
    at("/admin/secrets/acme-shipping-key");
    expect(screen.getByText(/connections could not be read/)).toBeInTheDocument();
    expect(rows()).toEqual(["acme-shipping", "acme-shipping-test"]);
  });

  it("shows neither state once it has its value", () => {
    h.one = { data: { ...mockWaitingSecret, waiting: false }, isLoading: false, error: null };
    at("/admin/secrets/acme-shipping-key");
    expect(screen.queryByText("Waiting for a value")).toBeNull();
    expect(screen.queryByText("Enter the value")).toBeNull();
    expect(screen.getByLabelText("New value")).toBeInTheDocument();
  });
});
