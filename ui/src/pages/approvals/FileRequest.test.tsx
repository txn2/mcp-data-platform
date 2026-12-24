import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { getResponse, http, HttpResponse, type HttpHandler } from "msw";
import type { ApprovalFile, ApprovalRequest } from "@/api/portal/hooks/approvals";
import { mockFileRequests } from "@/mocks/data/fileVersions";
import { mockResourceVersions } from "@/mocks/data/resources";
import { versionsForAsset } from "@/mocks/data/assetVersions";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { renderWithQuery, signIn, type SentRequest } from "@/test/applicationHarness";
import { ApprovalOpenPage, ApprovalsPage } from "./ApprovalsPage";
import { requestTitle } from "./ApprovalViews";
import { mayDecide } from "./DecideRequest";

// A file version's request (#2439): an approver who can open the file reads the
// version and compares it with the one approved before, one who cannot is told
// so, and the approval covers that version alone.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const files: HttpHandler[] = [
  http.get("/api/v1/resources/:id/versions", ({ params }) => {
    const versions = mockResourceVersions[String(params.id)];
    return versions ? HttpResponse.json({ versions, current: versions[0]!.version, max_versions: 10 }) : HttpResponse.json({ error: "not found" }, { status: 404 });
  }),
  http.get("/api/v1/resources/:id/versions/:version/content", ({ params }) => new HttpResponse(`shared line\nonly in version ${String(params.version)}\n`)),
  http.get("/api/v1/portal/assets/:id/versions", ({ params }) => {
    const data = versionsForAsset(String(params.id));
    return HttpResponse.json({ data, total: data.length, limit: 50, offset: 0 });
  }),
];

const base = mockFileRequests.find((r) => r.id === "apr_file_v7")!;

/** asked is the first request with what it says changed. */
function asked(over: Partial<ApprovalRequest>, file: Partial<ApprovalFile> = {}): ApprovalRequest {
  return { ...base, ...over, file: { ...base.file!, ...file } };
}

function serve(first: HttpHandler[] = []): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      sent.push({ method: init?.method ?? "GET", path: url.pathname + url.search, body });
      const res = await getResponse([...first, ...files, ...approvalHandlers], new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

async function open(id: string, email = "admin@example.com", admin = true, first: HttpHandler[] = []) {
  const sent = serve(first);
  const onNavigate = vi.fn();
  signIn(email, admin);
  renderWithQuery(<ApprovalOpenPage id={id} onNavigate={onNavigate} />);
  return { card: await screen.findByTestId(`approval-${id}`), sent, onNavigate };
}

const answering = (r: ApprovalRequest) => [http.get(`/api/v1/portal/approvals/${r.id}`, () => HttpResponse.json(r))];

describe("a file version's request", () => {
  it("says which version, who needs it, what was approved before, and who decides", async () => {
    const { card, onNavigate } = await open("apr_file_v7");
    expect(card).toHaveTextContent("File versionquery-templates.sqlversion 7Pending");
    expect(card).toHaveTextContent("Needed bysync-templates, 2 runs are waiting");
    expect(card).toHaveTextContent("KindResource");
    expect(card).toHaveTextContent("Uploaded bylee@example.com, 12/20/2026");
    expect(card).toHaveTextContent("Size8 KB, SHA-256 41d0e2…9c5a");
    expect(card).toHaveTextContent("Approved beforeVersion 6, by dana@example.com, 12/18/2026");
    expect(card).toHaveTextContent("Who decidesdana@example.com, operations, or an administrator");
    expect(card).toHaveTextContent("Expires12/27/2026");
    expect(within(card).getByTestId("file-rule")).toHaveTextContent("Approving covers version 7 alone. A newer version needs its own approval.");
    expect(card).toHaveTextContent("Sent to sam@example.com.");
    fireEvent.click(await within(card).findByRole("button", { name: "query-templates.sql" }));
    expect(onNavigate).toHaveBeenCalledWith("/resources/res-009");
    fireEvent.click(within(card).getByRole("button", { name: "sync-templates" }));
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-007");
  });

  it("opens the version asked about, not a newer one", async () => {
    const { card, sent } = await open("apr_file_v7");
    fireEvent.click(await within(card).findByRole("button", { name: "Open version 7" }));
    const dialog = await screen.findByRole("dialog", { name: "Version 7" });
    fireEvent.click(await within(dialog).findByRole("radio", { name: "Code" }));
    expect(within(dialog).getByTestId("version-source")).toHaveTextContent("only in version 7");
    expect(sent.filter((s) => s.path.endsWith("/content")).map((s) => s.path)).toEqual(["/api/v1/resources/res-009/versions/7/content"]);
    fireEvent.click(within(dialog).getAllByRole("button", { name: "Close" })[0]!);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("compares it with the version approved before", async () => {
    const { card } = await open("apr_file_v7");
    fireEvent.click(await within(card).findByRole("button", { name: "Compare with version 6" }));
    const dialog = await screen.findByRole("dialog", { name: "Changes in version 7" });
    await waitFor(() => expect(dialog).toHaveTextContent("only in version 6"));
    expect(dialog).toHaveTextContent("only in version 7");
  });

  it("shows an asset nobody approved before, which has no digest", async () => {
    const { card } = await open("apr_file_asset");
    expect(card).toHaveTextContent("KindAsset");
    expect(card).toHaveTextContent("Saved bylee@example.com");
    expect(card).toHaveTextContent("Approved beforeNo version");
    expect(card).not.toHaveTextContent("SHA-256");
    expect(await within(card).findByRole("button", { name: "Compare with version 4" })).toBeInTheDocument();
  });

  it("tells an approver who cannot open the file so, with no link and nothing to open", async () => {
    const { card } = await open("apr_file_closed", "dana@example.com", false);
    expect(await within(card).findByText("You cannot open this file, so its contents are not shown here.")).toBeInTheDocument();
    expect(within(card).queryByRole("button", { name: "price-list.xlsx" })).not.toBeInTheDocument();
    expect(within(card).queryByRole("button", { name: /^(Open|Compare)/ })).not.toBeInTheDocument();
    expect(within(card).getByRole("button", { name: "Approve" })).toBeInTheDocument();
  });

  it("says a version that is gone cannot be approved", async () => {
    const r = asked({ id: "apr_gone" }, { version: 2, kept: false });
    const { card } = await open("apr_gone", "admin@example.com", true, answering(r));
    expect(within(card).getByTestId("file-rule")).toHaveTextContent("Version 2 no longer exists, so it cannot be approved.");
    expect(card).not.toHaveTextContent("You cannot open this file");
  });

  it("offers the owner of the run that waits Withdraw, unless somebody else's waits too", async () => {
    const { card, sent } = await open("apr_file_v7", "sam@example.com", false);
    expect(within(card).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
    expect(within(card).getByRole("button", { name: "Withdraw request" })).toBeInTheDocument();
    expect(sent.every((s) => s.method === "GET")).toBe(true);
    cleanup();

    const shared = asked(
      { id: "apr_shared" },
      { needed_by: [...base.file!.needed_by, { script_id: "s2", script: "price-check", owner: "lee@example.com", runs: 1, waiting: 1 }] },
    );
    const two = await open("apr_shared", "sam@example.com", false, answering(shared));
    expect(two.card).toHaveTextContent("price-check, 1 run is waiting");
    expect(within(two.card).queryByRole("button", { name: "Withdraw request" })).not.toBeInTheDocument();
  });

  it("names a decided one's decision and offers nothing", async () => {
    const { card } = await open("apr_file_v5");
    expect(card).toHaveTextContent("Declined by dana@example.com");
    expect(card).toHaveTextContent("“The store join is missing.”");
    expect(within(card).queryByRole("button", { name: /^(Open version|Compare|Approve|Decline)/ })).not.toBeInTheDocument();
  });

  it("falls back to who asked first when no automation still needs it", async () => {
    const { card } = await open("apr_none", "admin@example.com", true, answering(asked({ id: "apr_none" }, { needed_by: [], approved_before: { version: 6, by: "dana@example.com" } })));
    expect(card).toHaveTextContent("Needed bysync-templates");
    expect(card).toHaveTextContent("Version 6, by dana@example.comWho");
  });
});

describe("the queue", () => {
  it("lists file versions as a type of their own", async () => {
    const sent = serve();
    signIn("admin@example.com", true);
    renderWithQuery(<ApprovalsPage onNavigate={vi.fn()} />);
    fireEvent.change(await screen.findByDisplayValue("All types"), { target: { value: "file" } });
    await waitFor(() => expect(sent.some((s) => s.path.includes("kind=file"))).toBe(true));
    expect(await screen.findByTestId("approval-apr_file_v7")).toBeInTheDocument();
  });

  it("titles one by the file, its version and who needs it", () => {
    expect(requestTitle(base)).toBe("query-templates.sql version 7 for sync-templates");
    expect(requestTitle({ ...base, file: undefined, script_name: undefined })).toBe("A file version 7");
  });
});

describe("who may decide", () => {
  it("is a named person or persona or an administrator, never one whose automation needs it", () => {
    expect(mayDecide(base, false, "dana@example.com", "")).toBe(true);
    expect(mayDecide(base, false, "kim@example.com", "operations")).toBe(true);
    expect(mayDecide(base, false, "kim@example.com", "analyst")).toBe(false);
    expect(mayDecide(base, false, "sam@example.com", "operations")).toBe(false);
    const both = asked({}, { needed_by: [{ script_id: "s2", script: "b", owner: "Dana@example.com", runs: 1, waiting: 0 }] });
    expect(mayDecide(both, false, "dana@example.com", "")).toBe(false);
    expect(mayDecide(both, true, "dana@example.com", "")).toBe(true);
  });
});
