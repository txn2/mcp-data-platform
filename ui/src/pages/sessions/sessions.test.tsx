import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { SessionPage as Page, SessionStep } from "@/api/portal/hooks/sessions";
import { mockSessionPage, mockSessions, mockSteps } from "@/mocks/data/sessions";
import { callHandlers } from "@/mocks/handlers/calls";
import { sessionHandlers } from "@/mocks/handlers/sessions";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { signIn } from "@/test/applicationHarness";
import { renderAt, serve } from "@/test/serve";
import { SessionRoutes } from "./SessionRoutes";
import { SessionPage } from "./page/SessionPage";

// Nothing is measured here, so a test says how wide the page is.
const page = vi.hoisted(() => ({ width: 1000 }));
vi.mock("@/hooks/useElementWidth", () => ({ useElementWidth: () => page.width }));

const ME = "sarah.chen@example.com";
const mine = mockSessions.filter((s) => s.person === ME);
const theirs = mockSessions.find((s) => s.person !== ME && s.kind === "agent")!;

beforeEach(() => {
  page.width = 1000;
  signIn(ME, true);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function open(address: string, ...first: HttpHandler[]) {
  const sent = serve(...first, ...sessionHandlers, ...callHandlers, ...sharedHandlers);
  renderAt(address, (at) => <SessionRoutes route={at.currentPath.split("?")[0]!} {...at} />);
  return sent;
}

function openMine(id: string, search = "", ...first: HttpHandler[]) {
  const sent = serve(...first, ...sessionHandlers, ...sharedHandlers);
  renderAt(`/activity/sessions/${id}${search}`, (at) => <SessionPage all={false} id={id} {...at} />);
  return sent;
}

describe("The list of sessions (#3311)", () => {
  it("says who, what kind, how many calls and what was saved, and opens one", async () => {
    const saved = mockSessions.find((s) => s.person === ME && s.assets > 0)!;
    page.width = 1400; // Every column has its place.
    open("/admin/sessions?f.saved=yes");
    await screen.findAllByRole("link", { name: saved.title });
    const row = await waitFor(() => {
      const found = screen.getAllByRole("row").find((r) => within(r).queryByRole("link", { name: saved.title }) && /\d assets?/.test(r.textContent ?? ""));
      expect(found).toBeDefined();
      return found!;
    });
    await waitFor(() => expect(row).toHaveTextContent("Sarah Chen"));
    expect(row).toHaveTextContent(/2 assets, \d+ insights/);
    expect(screen.getByText(/Sessions are kept for 90 days/)).toBeInTheDocument();
    fireEvent.click(within(row).getByRole("link", { name: saved.title }));
    expect(await screen.findByRole("heading", { level: 1, name: saved.title })).toBeInTheDocument();
  });

  it("names the tool by its title where no reason was given, and finds it by that", async () => {
    const without = mockSessions.filter((s) => s.title_from === "tool" || s.title_from === "tried");
    expect(without.length).toBeGreaterThan(0);
    for (const s of without) {
      const [first] = mockSteps(s.id);
      expect(s.title).toBe(s.title_from === "tried" ? `Tried the tool “${first!.tool_title}”` : `Began with “${first!.tool_title}”, no purpose given`);
      expect(s.title).not.toContain(first!.tool.replace(/_/g, " "));
    }
    open(`/admin/sessions?${new URLSearchParams({ q: without[0]!.title })}`);
    expect((await screen.findAllByRole("link", { name: without[0]!.title })).length).toBeGreaterThan(0);
  });

  it("asks the server for the sessions that failed", async () => {
    const sent = open("/admin/sessions");
    fireEvent.click(await screen.findByRole("button", { name: "More filters" }));
    fireEvent.click(within(await screen.findByRole("group", { name: "With failed calls" })).getByRole("checkbox"));
    await waitFor(() => expect(sent.some((s) => s.path.includes("f.failed=yes"))).toBe(true));
  });
});

describe("One session (#3312)", () => {
  it("lists what was done in order, and what was saved", async () => {
    const session = mine.find((s) => s.assets > 0)!;
    const page = mockSessionPage(session);
    openMine(session.id);
    expect(await screen.findByRole("heading", { level: 1, name: session.title })).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: page.saved_assets[0]!.name })).toHaveAttribute("href", expect.stringContaining(`/assets/${page.saved_assets[0]!.id}`));
    expect((await screen.findAllByText(/, acme-warehouse$/)).length).toBeGreaterThan(0);
  });

  it("shows a failed step with its reason, and goes on to the next one", async () => {
    const session = mine.find((s) => s.failed > 1)!;
    const [first] = mockSteps(session.id).filter((s) => s.failed);
    openMine(session.id, "?f.failed=yes");
    const [link] = await screen.findAllByRole("link", { name: first!.purpose ?? [first!.tool_title, first!.connection].filter(Boolean).join(", ") });
    fireEvent.click(link!);
    const drawer = await screen.findByRole("dialog");
    expect(await within(drawer).findByText("Error")).toBeInTheDocument();
    expect(drawer).toHaveTextContent(first!.error!.split("\n")[0]!);
    // Running it again is for an administrator.
    expect(within(drawer).queryByRole("link", { name: /Open in “Try it”/ })).toBeNull();
    fireEvent.click(within(drawer).getByRole("button", { name: /Next/ }));
    await waitFor(() => expect(within(drawer).getByText(/2 of/)).toBeInTheDocument());
  });

  it("tells an administrator who a guest is, every persona held, and the address signed in through (#2290, #2882)", async () => {
    const [step] = mockSteps(theirs.id);
    const event = { id: step!.event_id, timestamp: step!.at, user_id: "u", user_email: "u@example.com", signed_in_email: "dr@example.com", persona: "client-a", personas: ["client-a", "support"], allowed_by: "support", tool_name: "fetch", toolkit_kind: "search", success: true, duration_ms: 1, response_chars: 1, request_chars: 1, parameters: {} };
    open(
      `/admin/sessions/${theirs.id}?open=${step!.event_id}`,
      http.get("/api/v1/admin/audit/events/:id", () => HttpResponse.json(event)),
      http.get("/api/v1/admin/personas", () => HttpResponse.json({ personas: [{ name: "client-a", external: true }], total: 1 })),
      http.get("/api/v1/admin/tools/schemas", () => HttpResponse.json({ schemas: { fetch: { title: "Fetch" } } })),
    );
    const drawer = await screen.findByRole("dialog");
    expect(await within(drawer).findByText("External")).toBeInTheDocument();
    expect(within(drawer).getByText("Signed in as dr@example.com")).toBeInTheDocument();
    expect(await within(drawer).findByRole("link", { name: /Open in “Try it”/ })).toHaveAttribute("href", expect.stringContaining("/admin/tools/"));
    fireEvent.click(within(drawer).getByRole("button", { name: /technical details/i }));
    expect(within(drawer).getByText("client-a, support")).toBeInTheDocument();
    expect(within(drawer).getByText("Allowed by support")).toBeInTheDocument();
  });

  it("reads a running session again by itself, and says that it goes on", async () => {
    const page: Page = { ...mockSessionPage(mine[0]!), running: true };
    const steps: SessionStep[] = mockSteps(mine[0]!.id).slice(0, 1);
    openMine(
      page.id, "",
      http.get("/api/v1/portal/sessions/:id/page", () => HttpResponse.json(page)),
      http.get("/api/v1/portal/sessions/:id/steps", () => HttpResponse.json({ items: steps, total: 1, all: 1, page: 1, per_page: 50, filters: {}, names: {} })),
    );
    expect((await screen.findAllByText(/Running/)).length).toBeGreaterThan(0);
  });

  it("does not say whose a session is that is not the reader's", async () => {
    openMine(theirs.id);
    expect(await screen.findByText("Session not found")).toBeInTheDocument();
    expect(screen.queryByText(theirs.title)).toBeNull();
  });

  it("offers to try again when it did not load", async () => {
    openMine(mine[0]!.id, "", http.get("/api/v1/portal/sessions/:id/page", () => HttpResponse.json({ detail: "away" }, { status: 503 })));
    expect(await screen.findByText(/The session could not be loaded/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});
