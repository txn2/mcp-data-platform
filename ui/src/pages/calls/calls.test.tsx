import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { CallRecord } from "@/api/admin/types/calls";
import { Toasts } from "@/components/ui/toast";
import { hushToast } from "@/lib/toast";
import { mockCallRecords } from "@/mocks/data/calls";
import { callHandlers } from "@/mocks/handlers/calls";
import { sessionHandlers } from "@/mocks/handlers/sessions";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { CallRoutes } from "./CallRoutes";
import { CallsList } from "./CallsList";
import { CallPage } from "./page/CallPage";
import { requestText } from "./page/requestText";

const ME = "sarah.chen@example.com";
const waits = (c: CallRecord) => c.outcome === "satisfied" && !c.promoted_urn && !c.rejected_at && c.kind !== "graphql";
const queue = () => mockCallRecords.filter(waits).sort((a, b) => b.reuse_count - a.reuse_count);
const undecided = mockCallRecords.map((c) => ({ ...c }));

beforeEach(() => signIn(ME, true));
afterEach(() => {
  cleanup();
  act(() => hushToast());
  vi.unstubAllGlobals();
  // Each test finds the calls as they were.
  mockCallRecords.forEach((c, i) => {
    for (const key of ["promoted_urn", "promoted_at", "promoted_by", "rejected_at", "rejected_by", "rejection_note"] as const) c[key] = undecided[i]![key];
  });
});

function open(address: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...callHandlers, ...sessionHandlers, ...sharedHandlers);
  renderAt(address, (at) => <><CallRoutes route={at.currentPath.split("?")[0]!} {...at} /><Toasts /></>);
  return sent;
}
function openMine(id: string, ...first: HttpHandler[]) {
  serve(...first, ...callHandlers, ...sessionHandlers, ...sharedHandlers);
  renderAt(`/activity/calls/${id}`, (at) => <CallPage all={false} id={id} onNavigate={at.onNavigate} />);
}
const button = (name: string | RegExp) => screen.findByRole("button", { name });

describe("The list of calls (#3313)", () => {
  it("shows an administrator what waits for review, and declines one with a reason", async () => {
    const [first] = queue();
    const sent = open("/admin/calls?f.review=waiting&s=-reuse");
    const [actions] = await screen.findAllByRole("button", { name: /^Actions for/ });
    fireEvent.keyDown(actions!, { key: "Enter" });
    expect(screen.getByRole("menuitem", { name: "Publish for everyone…" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("menuitem", { name: "Decline…" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "It counts returns twice." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    await waitFor(() => expect(sent.find((s) => s.path.endsWith("/reject"))?.body).toEqual({ note: "It counts returns twice." }));
    fireEvent.click(await button("Undo"));
    await waitFor(() => expect(sent.some((s) => s.path.endsWith("/put-back"))).toBe(true));
    expect(queue().map((c) => c.id)).toContain(first!.id);
  });

  it("lets a person take back in their list only what they decided", async () => {
    const [own, other] = mockCallRecords.filter((c) => c.user_id === ME && waits(c));
    Object.assign(own!, { promoted_urn: "x", promoted_by: "Sarah.Chen@example.com" });
    Object.assign(other!, { promoted_urn: "x", promoted_by: "marcus.johnson@example.com" });
    serve(...callHandlers, ...sessionHandlers, ...sharedHandlers);
    renderAt("/activity/calls?f.review=published", (at) => <CallsList {...at} />);
    const offered: string[] = [];
    for (const actions of await screen.findAllByRole("button", { name: /^Actions for/ })) {
      fireEvent.keyDown(actions, { key: "Enter" });
      const menu = await screen.findByRole("menu");
      offered.push(within(menu).queryByRole("menuitem", { name: "Take it back…" }) ? "taken back" : "not");
      fireEvent.keyDown(menu, { key: "Escape" });
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    }
    expect(offered.sort()).toEqual(["not", "taken back"]);
  });

  it("says what each result means, and how long a call is kept", async () => {
    open("/admin/calls");
    expect(await screen.findByText(/One that nobody used is deleted after 90 days\./)).toBeInTheDocument();
    fireEvent.click(await button("More filters"));
    expect(await screen.findByText("It worked, but a later call in the same session asked the same data again")).toBeInTheDocument();
  });
});

describe("One call (#3314)", () => {
  it("leads to the operation a request called, and says when nothing describes it", async () => {
    const api = mockCallRecords.find((c) => c.kind === "api" && c.user_id === ME)!;
    const page = { ...api, reads: [], tool_title: "Call an API", retention_days: 90, queue: { total: 0, position: 0 } };
    const asked = { operation_id: "getForecast", spec: "weather", method: "GET", path: "/v1/forecast", summary: "Get the weekly forecast" };
    const answer = (more: object) => http.get("/api/v1/portal/calls/:id/page", () => HttpResponse.json({ ...page, connection: "weather-api", ...more }));
    openMine(api.id, answer({ asked }));
    expect(await screen.findByRole("link", { name: "Get the weekly forecast" })).toHaveAttribute("href", expect.stringContaining("/apis?connection=weather-api&spec=weather&op=getForecast"));
    expect(screen.getByText("GET /v1/forecast · weather-api")).toBeInTheDocument();
    expect(screen.getByText("Call an API")).toBeInTheDocument();
    cleanup();
    openMine(api.id, answer({}));
    expect(await screen.findByText("No description of this request was found in the API catalog.")).toBeInTheDocument();
  });

  it("publishes a call after asking, says who did it, and goes on to the next one", async () => {
    const [first] = queue();
    const sent = open(`/admin/calls/${first!.id}`);
    expect(await screen.findByText(/^1 of \d+ waiting for review/)).toBeInTheDocument();
    fireEvent.click(await button("Publish…"));
    const dialog = await screen.findByRole("dialog", { name: "Publish this for everyone?" });
    expect(dialog).toHaveTextContent("Results are not published.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Publish" }));
    const said = await screen.findByRole("heading", { level: 2, name: "Published" });
    await waitFor(() => expect(said).toHaveFocus());
    expect(sent.some((s) => s.path.endsWith(`/${first!.id}/promote`))).toBe(true);
    fireEvent.click(await button("Next one waiting"));
    expect(await button("Publish…")).toBeInTheDocument();
  });

  const VALUES = { path_params: { id: "INV-7" }, query_params: { full: true }, body: { note: "Paid twice", document: { content_ref: "mcp:asset:a1" } } };
  function askToPublish(...first: HttpHandler[]) {
    const [call] = queue();
    const page = http.get("/api/v1/admin/calls/:id/page", () => HttpResponse.json({ ...call, kind: "api", method: "GET", path: "/invoices/{id}", statement: "", review: "waiting", reads: [], values: VALUES, can_take_back: true, tool_title: "Call an API", retention_days: 90, queue: { total: 1, position: 1 } }));
    const sent = open(`/admin/calls/${call!.id}`, ...first, page, http.post("/api/v1/admin/calls/:id/promote", () => HttpResponse.json(call)));
    return { sent, body: () => sent.find((s) => s.path.endsWith("/promote"))?.body };
  }

  it("shows all that a request sent before it is published with it", async () => {
    const { body } = askToPublish();
    fireEvent.click(await button("Publish…"));
    const dialog = await screen.findByRole("dialog");
    expect(await within(dialog).findByText("Colleagues who can use this API see these values.")).toBeInTheDocument();
    const shown = within(dialog).getByRole("region", { name: "What was sent" });
    for (const line of ["id: INV-7", "full: true", "note: Paid twice", 'document: {"content_ref":"mcp:asset:a1"}']) expect(shown).toHaveTextContent(line);
    fireEvent.click(within(dialog).getByRole("button", { name: "Publish" }));
    await waitFor(() => expect(body()).toEqual({ with_values: true }));
  });

  it("publishes a request without what it sent, when that is left out", async () => {
    const { body } = askToPublish();
    fireEvent.click(await button("Publish…"));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(await within(dialog).findByRole("checkbox", { name: /^Leave these values out/ }));
    expect(within(dialog).getByText("These values are left out.")).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "Publish" }));
    await waitFor(() => expect(body()).toEqual({ with_values: false }));
  });

  it("does not offer to take back what somebody else decided", async () => {
    const mine = mockCallRecords.find((c) => c.user_id === ME && waits(c))!;
    Object.assign(mine, { promoted_urn: "x", promoted_by: "marcus.johnson@example.com", promoted_at: new Date().toISOString() });
    openMine(mine.id);
    expect(await screen.findByText("Only an administrator can take this back.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Take it back…" })).toBeNull();
  });

  it("does not offer to put back what somebody else declined, and leaves it to an administrator", async () => {
    const mine = mockCallRecords.find((c) => c.user_id === ME && waits(c))!;
    Object.assign(mine, { rejected_by: "marcus.johnson@example.com", rejected_at: new Date().toISOString() });
    openMine(mine.id);
    expect(await screen.findByText("Only an administrator can take this back.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Put it back for review" })).toBeNull();
    cleanup();
    open(`/admin/calls/${mine.id}`);
    expect(await button("Put it back for review")).toBeEnabled();
  });

  it("takes a published call back", async () => {
    const [first] = queue();
    Object.assign(first!, { promoted_urn: "x", promoted_by: ME, promoted_at: new Date().toISOString() });
    open(`/admin/calls/${first!.id}`);
    fireEvent.click(await button("Take it back…"));
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Take it back" }));
    expect(await screen.findByRole("heading", { name: "Publish it for everyone?" })).toBeInTheDocument();
  });

  it("shows the answer of the person who was faster, and changes nothing", async () => {
    const [first] = queue();
    const faster = http.post("/api/v1/admin/calls/:id/promote", () => {
      Object.assign(first!, { rejected_at: new Date().toISOString(), rejected_by: "marcus.johnson@example.com", rejection_note: "Old prices." });
      return HttpResponse.json({ detail: "faster", review: "declined", decided_by: "marcus.johnson@example.com" }, { status: 409 });
    });
    open(`/admin/calls/${first!.id}`, faster);
    fireEvent.click(await button("Publish…"));
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Publish" }));
    expect(await screen.findByText("Your answer was not used.")).toBeInTheDocument();
    expect(await screen.findByText("Old prices.")).toBeInTheDocument();
    expect(screen.queryByText("Published")).toBeNull();
  });

  it("keeps what was typed when declining does not work", async () => {
    const [first] = queue();
    open(`/admin/calls/${first!.id}`, http.post("/api/v1/admin/calls/:id/reject", () => HttpResponse.json({ detail: "The database is away." }, { status: 503 })));
    fireEvent.click(await button("Decline…"));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "Old prices." } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Decline" }));
    expect(await within(dialog).findByText("It was not declined.")).toBeInTheDocument();
    expect(within(dialog).getByRole("textbox")).toHaveValue("Old prices.");
  });

  it("says why a failed call failed, and that it cannot be published", async () => {
    const failed = mockCallRecords.find((c) => c.user_id === ME && c.outcome === "failed")!;
    openMine(failed.id);
    expect(await screen.findByText("Why it failed")).toBeInTheDocument();
    expect(screen.getByText("A call that failed cannot be published.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Publish…" })).toBeNull();
  });

  it("names the files that were sent for a reader who may open them, and only for them (#3201)", async () => {
    const sent = mockCallRecords.find((c) => c.files_sent?.length)!;
    openMine(sent.id);
    expect(await screen.findByText("Files it sent")).toBeInTheDocument();
    expect((await screen.findAllByText("A file you cannot open")).length).toBeGreaterThan(0);
  });

  it("does not say whose a call is that is not the reader's", async () => {
    openMine(mockCallRecords.find((c) => c.user_id !== ME)!.id);
    expect(await screen.findByText("This call is not here")).toBeInTheDocument();
    expect(screen.getByText(/A call that nothing came of is deleted after 90 days\./)).toBeInTheDocument();
  });
});

describe("The text of a request", () => {
  const call = { kind: "api", tool_name: "api_invoke_endpoint", method: "POST", path: "/envelopes" } as CallRecord;

  it("names each value that was sent, and a stored file by its part only", () => {
    const body = JSON.stringify({ subject: "Sign it", tags: ["a", "b"], document: { content_ref: "mcp:asset:a1" }, note: { content: "x", filename: "note.txt" } });
    expect(requestText({ ...call, files_sent: [{ part: "document", reference: "mcp:asset:a1", version: 3, size_bytes: 10 }] } as CallRecord, { path_params: { id: 7 }, query_params: { full: true }, body })).toBe(
      "POST /envelopes\n\nid: 7\nfull: true\nsubject: Sign it\ntags: a\ntags: b\nnote: note.txt\ndocument: a file, version 3",
    );
  });

  it("is only its line when nothing else is kept, and keeps a content that is no list of values", () => {
    expect(requestText(call)).toBe("POST /envelopes");
    expect(requestText(call, { body: "a,b" })).toBe("POST /envelopes\n\na,b");
  });
});
