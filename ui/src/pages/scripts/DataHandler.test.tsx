import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse, http, HttpResponse, type HttpHandler } from "msw";
import type { DataHandlerDetail } from "@/api/portal/hooks/scriptHandlers";
import { mockAssets } from "@/mocks/data/assets";
import { mockResources } from "@/mocks/data/resources";
import { mockScriptContracts } from "@/mocks/data/scripts";
import { handlerRouteMocks } from "@/mocks/handlers/handlerRoutes";
import { renderWithQuery, signIn, type SentRequest } from "@/test/applicationHarness";
import { DataHandler, DataHandlerForm, VersionsNotRunAlert } from "./DataHandler";
import { ScriptHandlers } from "./ScriptHandlers";

// A script's data event handlers (#2439): adding one for a resource or an asset
// the reader may choose, and the card of each.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const library: HttpHandler[] = [
  http.get("/api/v1/resources", ({ request }) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    const resources = mockResources.resources.filter((r) => r.filename.includes(q));
    return HttpResponse.json({ resources, total: resources.length });
  }),
  http.get("/api/v1/portal/assets", () => HttpResponse.json({ data: mockAssets, total: mockAssets.length, limit: 100, offset: 0 })),
  http.get("/api/v1/portal/assets/search", ({ request }) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    const data = mockAssets.filter((a) => a.name.toLowerCase().includes(q)).map((asset) => ({ asset, score: 1 }));
    return HttpResponse.json({ data, total: data.length, limit: 100, offset: 0 });
  }),
];

function serve(...first: HttpHandler[]): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      sent.push({ method: init?.method ?? "GET", path: url.pathname + url.search, body });
      const res = await getResponse([...first, ...library, ...handlerRouteMocks], new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

const files = async () => within(await screen.findByRole("listbox", { name: "Files" })).findAllByRole("option");

const written = (sent: SentRequest[]) => sent.filter((s) => s.method !== "GET");

const handler: DataHandlerDetail = {
  handler: "dh-1",
  kind: "data",
  type: "data",
  name: "sync-templates",
  file: "mcp:resource:res-009",
  file_kind: "resource",
  file_name: "query-templates.sql",
  approvers: ["dana@example.com", "operations"],
  enabled: true,
  environment: "",
  last_version: { version: 7, run_id: "sr_1", at: "2026-12-20T08:40:00Z" },
};

describe("adding a data event", () => {
  it("finds a file of the reader's own by name and sends its reference, approvers and environment", async () => {
    const sent = serve();
    signIn("marcus.johnson@example.com", false);
    const onDone = vi.fn();
    renderWithQuery(<DataHandlerForm scriptId="script-007" onDone={onDone} />);
    expect(screen.getByRole("button", { name: "Add data event" })).toBeDisabled();
    fireEvent.focus(screen.getByLabelText("File"));
    fireEvent.change(screen.getByLabelText("File"), { target: { value: "query" } });
    const list = await screen.findByRole("listbox", { name: "Files" });
    fireEvent.mouseDown(await within(list).findByRole("option", { name: /query-templates\.sql/ }));
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
    expect(screen.getByLabelText("File")).toHaveValue("query-templates.sql");
    fireEvent.change(screen.getByLabelText("Approvers"), { target: { value: "dana@example.com, operations" } });
    fireEvent.click(screen.getByRole("button", { name: "Add data event" }));
    await waitFor(() => expect(onDone).toHaveBeenCalledWith({ warning: undefined }));
    expect(written(sent)).toEqual([
      {
        method: "POST",
        path: "/api/v1/portal/scripts/script-007/handlers",
        body: { kind: "data", file: "mcp:resource:res-009", approvers: ["dana@example.com", "operations"], environment: "" },
      },
    ]);
  });

  it("offers only the reader's own files, and an administrator any", async () => {
    serve();
    signIn("alice@example.com", false);
    const first = renderWithQuery(<DataHandlerForm scriptId="s" onDone={vi.fn()} />);
    fireEvent.focus(screen.getByLabelText("File"));
    expect(await screen.findByText("No file you can choose matches.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Kind"), { target: { value: "asset" } });
    fireEvent.focus(screen.getByLabelText("File"));
    const mine = await files();
    expect(mine.filter((f) => f.textContent?.includes("alice@example.com"))).toHaveLength(mine.length);
    first.unmount();

    signIn("admin@example.com", true);
    renderWithQuery(<DataHandlerForm scriptId="s" onDone={vi.fn()} />);
    fireEvent.focus(screen.getByLabelText("File"));
    expect(await files()).toHaveLength(8);
  });

  it("picks with the keyboard, and takes a pasted reference as it is", async () => {
    const sent = serve();
    signIn("admin@example.com", true);
    renderWithQuery(<DataHandlerForm scriptId="script-007" onDone={vi.fn()} />);
    const field = screen.getByLabelText("File");
    fireEvent.focus(field);
    const [first] = await files();
    const name = first!.firstElementChild!.textContent;
    fireEvent.keyDown(field, { key: "ArrowDown" });
    fireEvent.keyDown(field, { key: "ArrowDown" });
    fireEvent.keyDown(field, { key: "ArrowUp" });
    expect(first).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(field, { key: "Enter" });
    expect(field).toHaveValue(name);
    fireEvent.keyDown(field, { key: "Escape" });

    fireEvent.change(field, { target: { value: "mcp:resource:res-009" } });
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add data event" }));
    await waitFor(() => expect(written(sent)).toHaveLength(1));
    expect(written(sent)[0]!.body).toMatchObject({ file: "mcp:resource:res-009" });
  });

  it("says why it was not added, naming the file as it was chosen", async () => {
    serve(
      http.post("/api/v1/portal/scripts/:id/handlers", () =>
        HttpResponse.json(
          { detail: "only the owner of mcp:resource:res-009 or an administrator can run an automation from it: not allowed" },
          { status: 403 },
        ),
      ),
    );
    signIn("marcus.johnson@example.com", false);
    const onDone = vi.fn();
    renderWithQuery(<DataHandlerForm scriptId="s" onDone={onDone} />);
    fireEvent.focus(screen.getByLabelText("File"));
    fireEvent.mouseDown(await screen.findByRole("option", { name: /query-templates\.sql/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add data event" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The handler was not added");
    expect(alert).toHaveTextContent("Only the owner of query-templates.sql or an administrator can run an automation from it.");
    expect(alert).not.toHaveTextContent("not allowed");
    expect(onDone).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onDone).toHaveBeenCalledWith();
  });

  it("says when the automation's owner was left out of the approvers", async () => {
    serve(http.post("/api/v1/portal/scripts/:id/handlers", () => HttpResponse.json({ ...handler, approvers: ["operations"] }, { status: 201 })));
    signIn("admin@example.com", true);
    const onDone = vi.fn();
    renderWithQuery(<DataHandlerForm scriptId="s" onDone={onDone} />);
    fireEvent.change(screen.getByLabelText("File"), { target: { value: "mcp:resource:res-009" } });
    fireEvent.change(screen.getByLabelText("Approvers"), { target: { value: "sam@example.com operations" } });
    fireEvent.click(screen.getByRole("button", { name: "Add data event" }));
    await waitFor(() => expect(onDone).toHaveBeenCalledWith({ warning: "sam@example.com owns the automation, so is not one of its approvers." }));
  });
});

describe("a data event's card", () => {
  it("shows its file, who approves a version and the last one it ran for", () => {
    serve();
    signIn("sam@example.com", false);
    renderWithQuery(<DataHandler scriptId="script-007" handler={handler} />);
    expect(screen.getByRole("link", { name: "query-templates.sql" })).toHaveAttribute("href", "/portal/resources/res-009");
    expect(screen.getByText(/, a resource/)).toBeInTheDocument();
    expect(screen.getByText("dana@example.com, operations")).toBeInTheDocument();
    expect(screen.getByText(/^v7, ran /)).toBeInTheDocument();
    expect(screen.queryByText("Environment")).not.toBeInTheDocument();
  });

  it("says administrators approve when nobody is named, and that none has run yet", () => {
    serve();
    signIn("sam@example.com", false);
    renderWithQuery(
      <DataHandler
        scriptId="s"
        handler={{ ...handler, file: "mcp:asset:ast-001", file_kind: "asset", file_name: "Store map", approvers: [], environment: "prod", last_version: undefined }}
      />,
    );
    expect(screen.getByRole("link", { name: "Store map" })).toHaveAttribute("href", "/portal/assets/ast-001");
    expect(screen.getByText(/, an asset/)).toBeInTheDocument();
    expect(screen.getByText("Administrators")).toBeInTheDocument();
    expect(screen.getByText("prod")).toBeInTheDocument();
    expect(screen.getByText("None yet")).toBeInTheDocument();
  });

  it("changes its approvers without its file, and turns it off", async () => {
    const sent = serve(
      http.put("/api/v1/portal/handlers/dh-1", () => HttpResponse.json({ ...handler, approvers: [] })),
      http.post("/api/v1/portal/handlers/dh-1/disable", () => HttpResponse.json({ detail: "only its owner may" }, { status: 403 })),
    );
    signIn("sam@example.com", false);
    renderWithQuery(<DataHandler scriptId="s" handler={handler} />);
    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    expect(screen.queryByLabelText("File")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Approvers")).toHaveValue("dana@example.com, operations");
    fireEvent.change(screen.getByLabelText("Approvers"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(await screen.findByRole("button", { name: "Turn off" }));
    expect(await screen.findByText("Only its owner may.")).toBeInTheDocument();
    expect(written(sent)).toEqual([
      { method: "PUT", path: "/api/v1/portal/handlers/dh-1", body: { kind: "data", approvers: [], environment: "" } },
      { method: "POST", path: "/api/v1/portal/handlers/dh-1/disable", body: undefined },
    ]);
  });

  it("counts the versions that started no run", () => {
    renderWithQuery(<VersionsNotRunAlert notRun={{ count: 1, version: 5, at: "2026-12-19T10:02:00Z", reason: "the script was turned off" }} />);
    const alert = screen.getByTestId("versions-not-run");
    expect(alert).toHaveTextContent("1 version started no run");
    expect(alert).toHaveTextContent(/The last was v5, .*\. The script was turned off\./);
  });
});

describe("a script's Handlers", () => {
  it("lists its data events, one whose file was deleted with nothing but Delete", async () => {
    serve();
    signIn("admin@example.com", true);
    renderWithQuery(<ScriptHandlers scriptId="script-007" contract={mockScriptContracts["script-007"]!} />);
    expect(await screen.findByText("Each new version of query-templates.sql")).toBeInTheDocument();
    expect(screen.getByTestId("versions-not-run")).toHaveTextContent("2 versions started no run");
    const gone = screen.getByText("A deleted file").closest<HTMLElement>("[data-testid='handler-row']")!;
    expect(gone).toHaveTextContent("Cannot run");
    expect(gone).toHaveTextContent("The resource it watched was deleted.");
    expect(within(gone).queryByRole("button", { name: "Turn off" })).not.toBeInTheDocument();
    expect(within(gone).queryByRole("button", { name: "Change" })).not.toBeInTheDocument();
  });
});
