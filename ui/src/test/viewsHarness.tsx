import { vi } from "vitest";
import { getResponse, http, HttpResponse, type RequestHandler } from "msw";
import type { ReactElement } from "react";
import { render } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { libraryHandlers } from "@/mocks/handlers/library";
import { resetViewMocks, viewHandlers } from "@/mocks/handlers/views";
import type { SentRequest } from "./applicationHarness";

// The saved views tests (#2505) answer every request from the MSW handlers
// the dev mock server and the screenshots use, so a component is tested
// against the routes and shapes the mocks hold to the API's swagger.

const personas = http.get("/api/v1/portal/share-personas", () =>
  HttpResponse.json({
    personas: [
      { name: "analyst", display_name: "Data Analyst", member_count: 14 },
      { name: "client-a", display_name: "Client A", external: true, member_count: 3 },
    ],
  }),
);
const collections = http.get("/api/v1/portal/collections", () =>
  HttpResponse.json({ data: [{ id: "col-001", name: "Month-end pack" }], total: 1, limit: 50, offset: 0 }),
);
const directory = http.get("/api/v1/portal/users", () => HttpResponse.json({ users: [] }));

/** serveViews routes fetch to the views handlers, ahead of any override given, and records each request. */
export function serveViews(...overrides: RequestHandler[]): SentRequest[] {
  resetViewMocks();
  const sent: SentRequest[] = [];
  const handlers = [...overrides, ...viewHandlers, ...libraryHandlers, personas, collections, directory];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      sent.push({ method: init?.method ?? "GET", path: url.pathname, body });
      const res = await getResponse(handlers, new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

/** renderViews renders ui under a fresh query client that does not retry. */
export function renderViews(ui: ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}
